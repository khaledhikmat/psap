package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/khaledhikmat/psap/model"
)

// CreateAssessment creates the asset (mode=new) or obtains the seeded asset (mode=existing),
// creates the assessment and its launch, and updates the asset to point at the assessment.
func (s *sqliteService) CreateAssessment(ctx context.Context, assessment model.Assessment, asset model.Asset, createAsset bool) error {
	if assessment.ID == "" || assessment.AssetID == "" {
		return fmt.Errorf("%w: assessment and asset IDs are required", ErrInvalid)
	}
	if assessment.Mode != model.NewAssetAssessmentMode && assessment.Mode != model.ExistingAssetAssessmentMode {
		return fmt.Errorf("%w: mode must be %q or %q", ErrInvalid, model.NewAssetAssessmentMode, model.ExistingAssetAssessmentMode)
	}
	if createAsset != (assessment.Mode == model.NewAssetAssessmentMode) {
		return fmt.Errorf("%w: assessment mode and asset creation disagree", ErrInvalid)
	}
	if assessment.CreatedBy == "" {
		assessment.CreatedBy = "assessment-api"
	}
	assessment.UpdatedBy = assessment.CreatedBy
	assessment.State = model.PendingLaunchAssessmentState
	started := time.Now().UTC()
	assessment.StartedAt = &started

	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		if createAsset {
			assessment.RequiresShield = false
			asset.ID = assessment.AssetID
			asset.State = model.PendingLaunchAssetState
			asset.CreatedBy = assessment.CreatedBy
			asset.UpdatedBy = assessment.CreatedBy
			asset.LastAssessmentID = &assessment.ID
			if err := insertRow(ctx, tx, assetsTable, asset); err != nil {
				return err
			}
		} else {
			stored, err := getRow[model.Asset](ctx, tx, assetsTable, "ASSET_ID = ?", assessment.AssetID)
			if err != nil {
				return err
			}
			// SHIELD depends on whether this asset has a different previous assessment, not on
			// whether this assessment was requested through the "new" or "existing" mode.
			assessment.RequiresShield = stored.LastAssessmentID != nil && *stored.LastAssessmentID != assessment.ID
			if stored.LastAssessmentID != nil {
				current, currentErr := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", *stored.LastAssessmentID)
				if currentErr == nil && current.State != model.CompletedAssessmentState && current.State != model.CancelledAssessmentState {
					return fmt.Errorf("%w: asset %s already has assessment %s in progress", ErrInvalidState, assessment.AssetID, current.ID)
				}
				if currentErr != nil && !errors.Is(currentErr, ErrNotFound) {
					return currentErr
				}
			}
			asset = stored
			asset.LastAssessmentID = &assessment.ID
			asset.State = model.PendingLaunchAssetState
			asset.UpdatedBy = assessment.CreatedBy
			if err := updateRow(ctx, tx, assetsTable, asset); err != nil {
				return err
			}
		}

		launchID := assessment.ID + "-launch"
		assessment.LaunchID = &launchID
		launch := model.Launch{
			ID: launchID, AssetID: assessment.AssetID, AssetmentID: assessment.ID,
			State: model.WaitingForAnswersLaunchState, CreatedBy: assessment.CreatedBy, UpdatedBy: assessment.CreatedBy,
		}
		if err := insertRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return insertRow(ctx, tx, launchesTable, launch)
	})
}

// SubmitAssessmentLaunch validates and stores the complete launch payload. It deliberately
// replaces the launch's previous selections, so a returned launch can be corrected and
// resubmitted without exposing incremental answer endpoints.
func (s *sqliteService) SubmitAssessmentLaunch(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, actor string, attested bool) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if assessment.State != model.PendingLaunchAssessmentState && assessment.State != model.LaunchChangesRequestedAssessmentState {
			return fmt.Errorf("%w: assessment is %s", ErrInvalidState, assessment.State)
		}
		if assessment.LaunchID == nil {
			return fmt.Errorf("%w: assessment has no launch", ErrInvalidState)
		}
		launch, err := getRow[model.Launch](ctx, tx, launchesTable, "ID = ?", *assessment.LaunchID)
		if err != nil {
			return err
		}
		questions, err := retrieveQuestionsByType(ctx, tx, model.LaunchQuestionType)
		if err != nil {
			return err
		}
		if err := validateCompleteSubmissions(questions, submissions); err != nil {
			return err
		}
		if !attested {
			return fmt.Errorf("%w: launch answers must be attested", ErrInvalid)
		}
		if err := replaceAnswers(ctx, tx, launchAnswersTable, "LAUNCH_ID", launch.ID, questions, submissions, actor); err != nil {
			return err
		}
		details, err := answerDetails(ctx, tx, launchAnswersTable, "LAUNCH_ID", launch.ID)
		if err != nil {
			return err
		}
		launch.Score = detailsScore(details)
		launch.State = model.WaitingForTierApprovalLaunchState
		attestedAt := time.Now().UTC()
		launch.AttestedBy, launch.AttestedAt, launch.UpdatedBy = actor, &attestedAt, actor
		launch.ReviewedBy, launch.ReviewedAt, launch.ReviewNote = "", nil, ""
		if err := updateRow(ctx, tx, launchesTable, launch); err != nil {
			return err
		}
		assessment.LaunchScore = launch.Score
		assessment.State = model.PendingLaunchReviewAssessmentState
		assessment.UpdatedBy = actor
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return setAssetState(ctx, tx, assessment, model.PendingTierValidationAssetState, actor)
	})
}

// ReviewAssessmentLaunch records the assessor's whole-launch decision. A kickback returns the
// assessment to the owner; accepting it unlocks the threat step.
func (s *sqliteService) ReviewAssessmentLaunch(ctx context.Context, assessmentID string, accepted bool, note, actor string) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if assessment.State != model.PendingLaunchReviewAssessmentState || assessment.LaunchID == nil {
			return fmt.Errorf("%w: assessment is not waiting for launch review", ErrInvalidState)
		}
		launch, err := getRow[model.Launch](ctx, tx, launchesTable, "ID = ?", *assessment.LaunchID)
		if err != nil {
			return err
		}
		reviewed := time.Now().UTC()
		launch.ReviewedBy, launch.ReviewedAt, launch.ReviewNote, launch.UpdatedBy = actor, &reviewed, note, actor
		if accepted {
			launch.State = model.AcceptedLaunchState
			assessment.State = model.PendingThreatAssessmentState
		} else {
			if note == "" {
				return fmt.Errorf("%w: a kickback needs a review note", ErrInvalid)
			}
			launch.State = model.ChangesRequestedLaunchState
			assessment.State = model.LaunchChangesRequestedAssessmentState
		}
		if err := updateRow(ctx, tx, launchesTable, launch); err != nil {
			return err
		}
		assessment.UpdatedBy = actor
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		if !accepted {
			return setAssetState(ctx, tx, assessment, model.PendingLaunchAssetState, actor)
		}
		threatID := assessment.ID + "-threat"
		assessment.ThreatID = &threatID
		assessment.UpdatedBy = actor
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return insertRow(ctx, tx, threatsTable, model.Threat{
			ID: threatID, AssetID: assessment.AssetID, AssetmentID: assessment.ID,
			State: model.OpenThreatState, CreatedBy: actor, UpdatedBy: actor,
		})
	})
}

// SubmitAssessmentThreat validates and stores the threat answers plus their evidence, then
// calculates the combined criticality score and suggested tier.
func (s *sqliteService) SubmitAssessmentThreat(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, evidences []model.EvidenceSubmission, actor string) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if assessment.State != model.PendingThreatAssessmentState || assessment.ThreatID == nil {
			return fmt.Errorf("%w: assessment is not waiting for threat questions", ErrInvalidState)
		}
		questions, err := retrieveQuestionsByType(ctx, tx, model.ThreatQuestionType)
		if err != nil {
			return err
		}
		if err := validateCompleteSubmissions(questions, submissions); err != nil {
			return err
		}
		if err := validateCompleteEvidences(questions, evidences); err != nil {
			return err
		}
		if err := replaceAnswers(ctx, tx, threatAnswersTable, "THREAT_ID", *assessment.ThreatID, questions, submissions, actor); err != nil {
			return err
		}
		if err := replaceThreatEvidence(ctx, tx, *assessment.ThreatID, evidences, actor); err != nil {
			return err
		}
		details, err := answerDetails(ctx, tx, threatAnswersTable, "THREAT_ID", *assessment.ThreatID)
		if err != nil {
			return err
		}
		threatScore := detailsScore(details)
		threat, err := getRow[model.Threat](ctx, tx, threatsTable, "ID = ?", *assessment.ThreatID)
		if err != nil {
			return err
		}
		threat.Score = int(math.Round(threatScore * 100))
		threat.State = model.SubmittedThreatState
		threat.UpdatedBy = actor
		if err := updateRow(ctx, tx, threatsTable, threat); err != nil {
			return err
		}
		assessment.ThreatScore = threatScore
		assessment.TierScore = assessment.LaunchScore*0.70 + threatScore*0.30
		tier, err := getRow[model.Tier](ctx, tx, tiersTable, "FROM_POINT <= ? AND TO_POINT >= ?", scorePoints(assessment.TierScore), scorePoints(assessment.TierScore))
		if err != nil {
			return err
		}
		assessment.CalculatedTierID = &tier.ID
		assessment.State = model.PendingTierAssessmentState
		assessment.UpdatedBy = actor
		return updateRow(ctx, tx, assessmentsTable, assessment)
	})
}

// FinalizeAssessmentTier accepts the generated tier, or records a documented override. New
// assets go directly to baselines; existing assets first get a shield.
func (s *sqliteService) FinalizeAssessmentTier(ctx context.Context, assessmentID, overrideTierID, overrideNote, actor string) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if assessment.State != model.PendingTierAssessmentState || assessment.CalculatedTierID == nil {
			return fmt.Errorf("%w: assessment is not waiting for tier confirmation", ErrInvalidState)
		}
		tierID := *assessment.CalculatedTierID
		if overrideTierID != "" {
			if _, err := getRow[model.Tier](ctx, tx, tiersTable, "ID = ?", overrideTierID); err != nil {
				return err
			}
			tierID = overrideTierID
		}
		if overrideTierID != "" && overrideTierID != *assessment.CalculatedTierID && overrideNote == "" {
			return fmt.Errorf("%w: changing the calculated tier needs a note", ErrInvalid)
		}
		assessment.TierID = &tierID
		assessment.TierApprovedBy = actor
		assessment.TierOverrideNote = overrideNote
		assessment.UpdatedBy = actor
		if assessment.LaunchID != nil {
			launch, err := getRow[model.Launch](ctx, tx, launchesTable, "ID = ?", *assessment.LaunchID)
			if err != nil {
				return err
			}
			launch.TierID, launch.State, launch.UpdatedBy = assessment.TierID, model.TierValidatedLaunchState, actor
			if err := updateRow(ctx, tx, launchesTable, launch); err != nil {
				return err
			}
		}
		if !assessment.RequiresShield {
			assessment.State = model.PendingBaselineAssessmentState
		} else {
			shieldID := assessment.ID + "-shield"
			assessment.ShieldID = &shieldID
			assessment.State = model.PendingShieldAssessmentState
			if err := insertRow(ctx, tx, shieldsTable, model.Shield{
				ID: shieldID, AssetID: assessment.AssetID, AssetmentID: assessment.ID,
				State: model.WaitingForAnswersShieldState, CreatedBy: actor, UpdatedBy: actor,
			}); err != nil {
				return err
			}
		}
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		assetState := model.PendingSecurityAssessmentAssetState
		if assessment.RequiresShield {
			assetState = model.PendingShieldAssetState
		}
		return setAssetState(ctx, tx, assessment, assetState, actor)
	})
}

func (s *sqliteService) SubmitAssessmentShield(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, actor string) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if !assessment.RequiresShield || assessment.State != model.PendingShieldAssessmentState || assessment.ShieldID == nil {
			return fmt.Errorf("%w: assessment is not waiting for shield questions", ErrInvalidState)
		}
		questions, err := retrieveQuestionsByType(ctx, tx, model.ShieldQuestionType)
		if err != nil {
			return err
		}
		if err := validateCompleteSubmissions(questions, submissions); err != nil {
			return err
		}
		if err := replaceAnswers(ctx, tx, shieldAnswersTable, "SHIELD_ID", *assessment.ShieldID, questions, submissions, actor); err != nil {
			return err
		}
		details, err := answerDetails(ctx, tx, shieldAnswersTable, "SHIELD_ID", *assessment.ShieldID)
		if err != nil {
			return err
		}
		shield, err := getRow[model.Shield](ctx, tx, shieldsTable, "ID = ?", *assessment.ShieldID)
		if err != nil {
			return err
		}
		shield.Score = int(math.Round(detailsScore(details)))
		shield.State, shield.UpdatedBy = model.CompletedShieldState, actor
		if err := updateRow(ctx, tx, shieldsTable, shield); err != nil {
			return err
		}
		assessment.State, assessment.UpdatedBy = model.PendingBaselineAssessmentState, actor
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return setAssetState(ctx, tx, assessment, model.PendingSecurityAssessmentAssetState, actor)
	})
}

// SubmitAssessmentBaselines records met/gap/exception for every tier baseline and creates
// ActionItem rows only for gaps. Existing action items are replaced atomically.
func (s *sqliteService) SubmitAssessmentBaselines(ctx context.Context, assessmentID string, submissions []model.BaselineSubmission, actor string) error {
	actor = actorOrDefault(actor, "assessment-api")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
		if err != nil {
			return err
		}
		if assessment.State != model.PendingBaselineAssessmentState || assessment.TierID == nil {
			return fmt.Errorf("%w: assessment is not waiting for baseline decisions", ErrInvalidState)
		}
		baselines, err := listRows[model.Baseline](ctx, tx, baselinesTable, "TIER_ID = ?", *assessment.TierID)
		if err != nil {
			return err
		}
		if len(submissions) != len(baselines) {
			return fmt.Errorf("%w: %d baseline decisions required", ErrInvalid, len(baselines))
		}
		known := map[string]bool{}
		for _, baseline := range baselines {
			known[baseline.ID] = true
		}
		seen := map[string]bool{}
		for _, submission := range submissions {
			if !known[submission.BaselineID] || seen[submission.BaselineID] {
				return fmt.Errorf("%w: invalid or duplicate baseline %q", ErrInvalid, submission.BaselineID)
			}
			seen[submission.BaselineID] = true
			if submission.Disposition != model.BaselineMet && submission.Disposition != model.BaselineGap && submission.Disposition != model.BaselineException {
				return fmt.Errorf("%w: unknown baseline disposition %q", ErrInvalid, submission.Disposition)
			}
			if submission.Disposition == model.BaselineException && submission.Reference == "" && submission.Note == "" {
				return fmt.Errorf("%w: exception baseline %s needs a note or reference", ErrInvalid, submission.BaselineID)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ASSESSMENT_BASELINES WHERE ASSESSMENT_ID = ?`, assessment.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ACTION_ITEMS WHERE ASSESSMENT_ID = ?`, assessment.ID); err != nil {
			return err
		}
		gaps := 0
		for _, submission := range submissions {
			decision := model.AssessmentBaseline{
				ID: assessment.ID + "-" + submission.BaselineID, AssessmentID: assessment.ID, BaselineID: submission.BaselineID,
				Disposition: submission.Disposition, Note: submission.Note, Reference: submission.Reference,
				DecidedBy: actor, CreatedBy: actor, UpdatedBy: actor,
			}
			if err := insertRow(ctx, tx, assessmentBaselinesTable, decision); err != nil {
				return err
			}
			if submission.Disposition == model.BaselineGap {
				gaps++
				item := model.ActionItem{ID: decision.ID + "-action", BaselineID: submission.BaselineID, AssessmentID: assessment.ID, State: model.GapActionItemState, CreatedBy: actor, UpdatedBy: actor}
				if err := insertRow(ctx, tx, actionItemsTable, item); err != nil {
					return err
				}
			}
		}
		completed := time.Now().UTC()
		resultBytes, _ := json.Marshal(struct {
			Tier string `json:"tierId"`
			Gaps int    `json:"gaps"`
		}{Tier: *assessment.TierID, Gaps: gaps})
		result := string(resultBytes)
		assessment.State, assessment.CompletedAt, assessment.Result, assessment.UpdatedBy = model.CompletedAssessmentState, &completed, &result, actor
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return setAssetState(ctx, tx, assessment, model.ImplementedAssetState, actor)
	})
}

func (s *sqliteService) RetrieveThreatByID(ctx context.Context, id string) (model.Threat, error) {
	return getRow[model.Threat](ctx, s.db, threatsTable, "ID = ?", id)
}

func (s *sqliteService) RetrieveAssessmentBaselines(ctx context.Context, assessmentID string) ([]model.AssessmentBaseline, error) {
	return listRows[model.AssessmentBaseline](ctx, s.db, assessmentBaselinesTable, "ASSESSMENT_ID = ?", assessmentID)
}

func validateCompleteSubmissions(questions []model.Question, submissions []model.AnswerSubmission) error {
	byQuestion := map[string]model.Question{}
	for _, q := range questions {
		byQuestion[q.ID] = q
	}
	seen := map[string]bool{}
	for _, submission := range submissions {
		q, ok := byQuestion[submission.QuestionID]
		if !ok {
			return fmt.Errorf("%w: unknown question %q", ErrInvalid, submission.QuestionID)
		}
		if seen[q.ID] {
			return fmt.Errorf("%w: question %q submitted twice", ErrInvalid, q.ID)
		}
		seen[q.ID] = true
		if len(submission.AnswerIDs) == 0 || (len(submission.AnswerIDs) > 1 && !q.AllowMultipleAnswers) {
			return fmt.Errorf("%w: invalid selection count for question %q", ErrInvalid, q.ID)
		}
		owned := map[string]bool{}
		for _, answer := range q.Answers {
			owned[answer.ID] = true
		}
		picked := map[string]bool{}
		for _, answerID := range submission.AnswerIDs {
			if !owned[answerID] {
				return fmt.Errorf("%w: answer %q does not belong to question %q", ErrInvalid, answerID, q.ID)
			}
			if picked[answerID] {
				return fmt.Errorf("%w: answer %q selected twice for question %q", ErrInvalid, answerID, q.ID)
			}
			picked[answerID] = true
		}
	}
	missing := []string{}
	for _, q := range questions {
		if !seen[q.ID] {
			missing = append(missing, q.ID)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("%w: unanswered questions: %v", ErrInvalid, missing)
	}
	return nil
}

func validateCompleteEvidences(questions []model.Question, evidences []model.EvidenceSubmission) error {
	byQuestion := map[string]bool{}
	for _, q := range questions {
		if q.EvidenceRequired {
			byQuestion[q.ID] = true
		}
	}
	provided := map[string]bool{}
	for _, e := range evidences {
		if provided[e.QuestionID] {
			return fmt.Errorf("%w: question %q has duplicate evidence", ErrInvalid, e.QuestionID)
		}
		provided[e.QuestionID] = true
		if !byQuestion[e.QuestionID] {
			return fmt.Errorf("%w: evidence for non-required question %q", ErrInvalid, e.QuestionID)
		}
		if e.Description == "" && e.URL == "" {
			return fmt.Errorf("%w: evidence for question %q is empty", ErrInvalid, e.QuestionID)
		}
	}
	for id := range byQuestion {
		if !provided[id] {
			return fmt.Errorf("%w: missing evidence for question %q", ErrInvalid, id)
		}
	}
	return nil
}

func replaceAnswers(ctx context.Context, tx *sqlx.Tx, t table, scopeCol, scopeID string, questions []model.Question, submissions []model.AnswerSubmission, actor string) error {
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s = ?", t.name, scopeCol), scopeID); err != nil {
		return err
	}
	for _, submission := range submissions {
		for _, answerID := range submission.AnswerIDs {
			id := scopeID + "-" + answerID
			switch t.name {
			case launchAnswersTable.name:
				if err := insertRow(ctx, tx, t, model.LaunchAnswer{ID: id, QuestionID: submission.QuestionID, LaunchID: scopeID, AnswerID: answerID, SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor}); err != nil {
					return err
				}
			case shieldAnswersTable.name:
				if err := insertRow(ctx, tx, t, model.ShieldAnswer{ID: id, QuestionID: submission.QuestionID, ShieldID: scopeID, AnswerID: answerID, SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor}); err != nil {
					return err
				}
			case threatAnswersTable.name:
				if err := insertRow(ctx, tx, t, model.ThreatAnswer{ID: id, QuestionID: submission.QuestionID, ThreatID: scopeID, AnswerID: answerID, SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor}); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unsupported answers table %s", t.name)
			}
		}
	}
	return nil
}

func replaceThreatEvidence(ctx context.Context, tx *sqlx.Tx, threatID string, evidences []model.EvidenceSubmission, actor string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM THREAT_EVIDENCES WHERE THREAT_ID = ?", threatID); err != nil {
		return err
	}
	for _, evidence := range evidences {
		desc, url := evidence.Description, evidence.URL
		if err := insertRow(ctx, tx, threatEvidencesTable, model.ThreatEvidence{
			ID: threatID + "-" + evidence.QuestionID + "-evidence", QuestionID: evidence.QuestionID, ThreatID: threatID,
			Desc: &desc, URL: &url, SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
		}); err != nil {
			return err
		}
	}
	return nil
}

func detailsScore(details []model.UserAnswerDetail) float64 {
	total := 0.0
	for _, detail := range details {
		if detail.QuestionWeightType == model.CoefficientWeightType {
			total += detail.AnswerWeight * detail.QuestionWeight
		}
	}
	return math.Round(total*10000) / 10000
}

func scorePoints(score float64) int { return int(math.Floor(score*100 + 1e-6)) }

var _ = errors.Is
