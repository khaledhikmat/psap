package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/khaledhikmat/psap/model"
)

// InitiateLaunch starts a launch in the waiting-for-answers state and cancels any launch of
// the same asset that has not finished. It creates the launch's assessment and makes it the
// asset's last one.
func (s *sqliteService) InitiateLaunch(ctx context.Context, launch model.Launch) error {
	if launch.ID == "" || launch.AssetID == "" {
		return errors.New("launch ID and asset ID are required")
	}
	launch.State = model.WaitingForAnswersLaunchState
	if launch.CreatedBy == "" {
		launch.CreatedBy = "data-service"
	}
	if launch.UpdatedBy == "" {
		launch.UpdatedBy = launch.CreatedBy
	}
	if launch.AssetmentID == "" {
		launch.AssetmentID = "assessment-" + launch.ID
	}
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		asset, err := getRow[model.Asset](ctx, tx, assetsTable, "ASSET_ID = ?", launch.AssetID)
		if err != nil {
			return err
		}
		previous, err := listRows[model.Launch](ctx, tx, launchesTable, "ASSET_ID = ?", launch.AssetID)
		if err != nil {
			return err
		}
		for _, old := range previous {
			if launchIsTerminal(old.State) {
				continue
			}
			old.State = model.CancelledLaunchState
			old.UpdatedBy = launch.UpdatedBy
			if err := updateRow(ctx, tx, launchesTable, old); err != nil {
				return err
			}
			if err := cancelAssessment(ctx, tx, old.AssetmentID, launch.UpdatedBy); err != nil {
				return err
			}
		}

		started := time.Now().UTC()
		assessment := model.Assessment{
			ID:        launch.AssetmentID,
			AssetID:   launch.AssetID,
			LaunchID:  &launch.ID,
			State:     model.PendingLaunchAssessmentState,
			StartedAt: &started,
			CreatedBy: launch.CreatedBy,
			UpdatedBy: launch.UpdatedBy,
		}
		if err := insertRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		if err := insertRow(ctx, tx, launchesTable, launch); err != nil {
			return err
		}
		asset.LastAssessmentID = &assessment.ID
		asset.State = model.PendingLaunchAssetState
		asset.UpdatedBy = launch.UpdatedBy
		return updateRow(ctx, tx, assetsTable, asset)
	})
}

// UpdateLaunch overwrites the launch and keeps its assessment and asset in step with the
// launch's state.
func (s *sqliteService) UpdateLaunch(ctx context.Context, launch model.Launch) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		if err := updateRow(ctx, tx, launchesTable, launch); err != nil {
			return err
		}
		return syncLaunchAssessment(ctx, tx, launch)
	})
}

// ValidateLaunchTier validates a launch that waits for tier approval. A non-empty tierID
// overrides the calculated tier and must be a known tier.
func (s *sqliteService) ValidateLaunchTier(ctx context.Context, launchID, tierID, actor string) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		launch, err := getRow[model.Launch](ctx, tx, launchesTable, "ID = ?", launchID)
		if err != nil {
			return err
		}
		if launch.State != model.WaitingForTierApprovalLaunchState {
			return fmt.Errorf("%w: launch is %s, want %s", ErrInvalidState, launch.State, model.WaitingForTierApprovalLaunchState)
		}
		if tierID != "" {
			if _, err := getRow[model.Tier](ctx, tx, tiersTable, "ID = ?", tierID); err != nil {
				return err
			}
			launch.TierID = &tierID
		}
		if launch.TierID == nil || *launch.TierID == "" {
			return fmt.Errorf("%w: launch has no calculated tier", ErrInvalidState)
		}
		launch.State = model.TierValidatedLaunchState
		launch.UpdatedBy = actorOrDefault(actor, "data-service")
		if err := updateRow(ctx, tx, launchesTable, launch); err != nil {
			return err
		}
		return syncLaunchAssessment(ctx, tx, launch)
	})
}

// syncLaunchAssessment moves the launch's assessment, and the asset when the assessment is its
// last one, to the state that matches the launch state.
func syncLaunchAssessment(ctx context.Context, tx *sqlx.Tx, launch model.Launch) error {
	assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", launch.AssetmentID)
	if errors.Is(err, ErrNotFound) {
		return nil // a launch created without InitiateLaunch has no assessment
	}
	if err != nil {
		return err
	}

	var assetState model.AssetState
	switch launch.State {
	case model.WaitingForAnswersLaunchState, model.AnswersSubmittedLaunchState:
		assessment.State, assetState = model.PendingLaunchAssessmentState, model.PendingLaunchAssetState
	case model.WaitingForTierApprovalLaunchState:
		assessment.State, assetState = model.PendingTierValidationAssessmentState, model.PendingTierValidationAssetState
	case model.TierValidatedLaunchState:
		assessment.State, assetState = model.PendingShieldAssessmentState, model.PendingShieldAssetState
		assessment.TierID = launch.TierID
	case model.TimedOutLaunchState, model.CancelledLaunchState:
		if assessment.State == model.PendingLaunchAssessmentState || assessment.State == model.PendingTierValidationAssessmentState {
			assessment.State = model.CancelledAssessmentState
		}
		assetState = model.PendingLaunchAssetState
	default:
		return nil
	}
	assessment.UpdatedBy = launch.UpdatedBy
	if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
		return err
	}
	return setAssetState(ctx, tx, assessment, assetState, launch.UpdatedBy)
}

// cancelAssessment cancels an assessment whose launch was replaced before a tier was validated.
func cancelAssessment(ctx context.Context, tx *sqlx.Tx, assessmentID, actor string) error {
	assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", assessmentID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if assessment.State != model.PendingLaunchAssessmentState && assessment.State != model.PendingTierValidationAssessmentState {
		return nil
	}
	assessment.State = model.CancelledAssessmentState
	assessment.UpdatedBy = actor
	return updateRow(ctx, tx, assessmentsTable, assessment)
}

// setAssetState sets the state of the assessment's asset, but only while the assessment is the
// asset's last one: an older assessment must not overwrite a newer one's state.
func setAssetState(ctx context.Context, tx *sqlx.Tx, assessment model.Assessment, state model.AssetState, actor string) error {
	asset, err := getRow[model.Asset](ctx, tx, assetsTable, "ASSET_ID = ?", assessment.AssetID)
	if err != nil {
		return err
	}
	if asset.LastAssessmentID == nil || *asset.LastAssessmentID != assessment.ID {
		return nil
	}
	asset.State = state
	asset.UpdatedBy = actor
	return updateRow(ctx, tx, assetsTable, asset)
}

// InitiateShield starts a shield in the waiting-for-answers state and cancels any shield of
// the same asset that has not finished. The shield joins the assessment named by its
// AssetmentID; a new assessment is created when there is none.
func (s *sqliteService) InitiateShield(ctx context.Context, shield model.Shield) error {
	if shield.ID == "" || shield.AssetID == "" {
		return errors.New("shield ID and asset ID are required")
	}
	shield.State = model.WaitingForAnswersShieldState
	if shield.CreatedBy == "" {
		shield.CreatedBy = "data-service"
	}
	if shield.UpdatedBy == "" {
		shield.UpdatedBy = shield.CreatedBy
	}
	if shield.AssetmentID == "" {
		shield.AssetmentID = "assessment-" + shield.ID
	}
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		asset, err := getRow[model.Asset](ctx, tx, assetsTable, "ASSET_ID = ?", shield.AssetID)
		if err != nil {
			return err
		}
		previous, err := listRows[model.Shield](ctx, tx, shieldsTable, "ASSET_ID = ?", shield.AssetID)
		if err != nil {
			return err
		}
		for _, old := range previous {
			if shieldIsTerminal(old.State) {
				continue
			}
			old.State = model.CancelledShieldState
			old.UpdatedBy = shield.UpdatedBy
			if err := updateRow(ctx, tx, shieldsTable, old); err != nil {
				return err
			}
		}
		if err := insertRow(ctx, tx, shieldsTable, shield); err != nil {
			return err
		}

		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", shield.AssetmentID)
		if errors.Is(err, ErrNotFound) {
			started := time.Now().UTC()
			assessment = model.Assessment{
				ID:        shield.AssetmentID,
				AssetID:   shield.AssetID,
				ShieldID:  &shield.ID,
				State:     model.PendingShieldAssessmentState,
				StartedAt: &started,
				CreatedBy: shield.CreatedBy,
				UpdatedBy: shield.UpdatedBy,
			}
			if err := insertRow(ctx, tx, assessmentsTable, assessment); err != nil {
				return err
			}
			asset.LastAssessmentID = &assessment.ID
			asset.State = model.PendingShieldAssetState
			asset.UpdatedBy = shield.UpdatedBy
			return updateRow(ctx, tx, assetsTable, asset)
		}
		if err != nil {
			return err
		}
		if assessment.AssetID != shield.AssetID {
			return fmt.Errorf("%w: assessment %s belongs to another asset", ErrInvalidState, assessment.ID)
		}
		assessment.ShieldID = &shield.ID
		if assessment.State == model.ShieldedAssessmentState {
			// A new shield re-opens a shielded assessment.
			assessment.State = model.PendingShieldAssessmentState
			assessment.CompletedAt = nil
			if err := setAssetState(ctx, tx, assessment, model.PendingShieldAssetState, shield.UpdatedBy); err != nil {
				return err
			}
		}
		assessment.UpdatedBy = shield.UpdatedBy
		return updateRow(ctx, tx, assessmentsTable, assessment)
	})
}

// CompleteShield completes a shield that waits for evidences, records its score and
// completes its assessment.
func (s *sqliteService) CompleteShield(ctx context.Context, shieldID string, score int, actor string) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		shield, err := getRow[model.Shield](ctx, tx, shieldsTable, "ID = ?", shieldID)
		if err != nil {
			return err
		}
		if shield.State != model.WaitingForEvidencesShieldState {
			return fmt.Errorf("%w: shield is %s, want %s", ErrInvalidState, shield.State, model.WaitingForEvidencesShieldState)
		}
		shield.Score = score
		shield.State = model.CompletedShieldState
		shield.UpdatedBy = actorOrDefault(actor, "data-service")
		if err := updateRow(ctx, tx, shieldsTable, shield); err != nil {
			return err
		}

		assessment, err := getRow[model.Assessment](ctx, tx, assessmentsTable, "ID = ?", shield.AssetmentID)
		if errors.Is(err, ErrNotFound) {
			return nil // a shield created without InitiateShield has no assessment
		}
		if err != nil {
			return err
		}
		completed := time.Now().UTC()
		assessment.ShieldID = &shield.ID
		assessment.State = model.ShieldedAssessmentState
		assessment.CompletedAt = &completed
		assessment.UpdatedBy = shield.UpdatedBy
		if err := updateRow(ctx, tx, assessmentsTable, assessment); err != nil {
			return err
		}
		return setAssetState(ctx, tx, assessment, model.ShieldedAssetState, shield.UpdatedBy)
	})
}

// SaveLaunchEvidences upserts evidence for launch questions that are already answered.
func (s *sqliteService) SaveLaunchEvidences(ctx context.Context, launchID string, submissions []model.EvidenceSubmission, actor string) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := getRow[model.Launch](ctx, tx, launchesTable, "ID = ?", launchID); err != nil {
			return err
		}
		return saveEvidences(ctx, tx, evidenceScope[model.LaunchEvidence]{
			col: "LAUNCH_ID", answers: launchAnswersTable, evidences: launchEvidencesTable, questionType: model.LaunchQuestionType,
			build: func(id, questionID string, desc, url *string, actor string) model.LaunchEvidence {
				return model.LaunchEvidence{
					ID: id, QuestionID: questionID, LaunchID: launchID, Desc: desc, URL: url,
					SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
				}
			},
		}, launchID, submissions, actor)
	})
}

// SaveShieldEvidences upserts evidence for shield questions that are already answered. The
// shield must be waiting for evidences.
func (s *sqliteService) SaveShieldEvidences(ctx context.Context, shieldID string, submissions []model.EvidenceSubmission, actor string) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		shield, err := getRow[model.Shield](ctx, tx, shieldsTable, "ID = ?", shieldID)
		if err != nil {
			return err
		}
		if shield.State != model.WaitingForEvidencesShieldState {
			return fmt.Errorf("%w: shield is %s, want %s", ErrInvalidState, shield.State, model.WaitingForEvidencesShieldState)
		}
		return saveEvidences(ctx, tx, evidenceScope[model.ShieldEvidence]{
			col: "SHIELD_ID", answers: shieldAnswersTable, evidences: shieldEvidencesTable, questionType: model.ShieldQuestionType,
			build: func(id, questionID string, desc, url *string, actor string) model.ShieldEvidence {
				return model.ShieldEvidence{
					ID: id, QuestionID: questionID, ShieldID: shieldID, Desc: desc, URL: url,
					SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
				}
			},
		}, shieldID, submissions, actor)
	})
}

// SaveThreatEvidences upserts evidence for threat questions that are already answered.
func (s *sqliteService) SaveThreatEvidences(ctx context.Context, threatID string, submissions []model.EvidenceSubmission, actor string) error {
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		return saveEvidences(ctx, tx, evidenceScope[model.ThreatEvidence]{
			col: "THREAT_ID", answers: threatAnswersTable, evidences: threatEvidencesTable, questionType: model.ThreatQuestionType,
			build: func(id, questionID string, desc, url *string, actor string) model.ThreatEvidence {
				return model.ThreatEvidence{
					ID: id, QuestionID: questionID, ThreatID: threatID, Desc: desc, URL: url,
					SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
				}
			},
		}, threatID, submissions, actor)
	})
}

// evidenceScope describes the kind of assessment a piece of evidence belongs to.
type evidenceScope[T any] struct {
	col          string // column that holds the launch, shield or threat ID
	answers      table  // the scope's answers table
	evidences    table  // the scope's evidences table
	questionType model.QuestionType
	build        func(id, questionID string, desc, url *string, actor string) T
}

// saveEvidences upserts one evidence per submitted question. Evidence only attaches to a
// question of the scope's type that already has an answer, and its ID derives from the scope
// and question, so repeating a submission changes nothing.
func saveEvidences[T any](ctx context.Context, tx *sqlx.Tx, scope evidenceScope[T], scopeID string, submissions []model.EvidenceSubmission, actor string) error {
	actor = actorOrDefault(actor, "data-service")
	questions, err := retrieveQuestionsByType(ctx, tx, scope.questionType)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(questions))
	for _, question := range questions {
		known[question.ID] = true
	}

	seen := make(map[string]bool, len(submissions))
	for _, submission := range submissions {
		if seen[submission.QuestionID] {
			return fmt.Errorf("%w: question %q has evidence more than once", ErrInvalid, submission.QuestionID)
		}
		seen[submission.QuestionID] = true
		if !known[submission.QuestionID] {
			return fmt.Errorf("%w: %q is not a %s question", ErrInvalid, submission.QuestionID, scope.questionType)
		}

		var answered int
		query := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s = ? AND QUESTION_ID = ?", scope.answers.name, scope.col)
		if err := tx.GetContext(ctx, &answered, query, scopeID, submission.QuestionID); err != nil {
			return err
		}
		if answered == 0 {
			return fmt.Errorf("%w: question %q has no answer to attach evidence to", ErrInvalid, submission.QuestionID)
		}

		id := scopeID + "-" + submission.QuestionID + "-evidence"
		desc, url := submission.Description, submission.URL
		row := scope.build(id, submission.QuestionID, &desc, &url, actor)

		var exists int
		query = fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE ID = ?", scope.evidences.name)
		if err := tx.GetContext(ctx, &exists, query, id); err != nil {
			return err
		}
		if exists == 0 {
			err = insertRow(ctx, tx, scope.evidences, row)
		} else {
			err = updateRow(ctx, tx, scope.evidences, row)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func launchIsTerminal(state model.LaunchState) bool {
	return state == model.TierValidatedLaunchState || state == model.TimedOutLaunchState || state == model.CancelledLaunchState
}

func shieldIsTerminal(state model.ShieldState) bool {
	return state == model.CompletedShieldState || state == model.TimedOutShieldState || state == model.CancelledShieldState
}

func actorOrDefault(actor, fallback string) string {
	if actor == "" {
		return fallback
	}
	return actor
}
