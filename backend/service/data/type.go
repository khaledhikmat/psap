package data

import (
	"context"
	"errors"

	"github.com/khaledhikmat/psap/model"
)

var (
	// ErrNotFound is returned when a retrieve or update targets an ID (or name) that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyExists is returned when a new entity's ID is already taken.
	ErrAlreadyExists = errors.New("already exists")
	// ErrInvalid is returned (wrapped) for an answer or evidence submission that can never be saved
	// (unknown question, an answer of another question, no answer). Retrying does not help.
	ErrInvalid = errors.New("invalid answer")
	// ErrInvalidState is returned when a state transition is attempted from the wrong state.
	ErrInvalidState = errors.New("invalid entity state")
)

type IService interface {
	// Finalize releases the service's resources (e.g. closes the database). The service must
	// not be used afterwards.
	Finalize()

	// The reference data (workers, tiers, baselines, assets and questions with their answers) is
	// seeded into the database and is read-only through this service. Assets are the exception
	// only in that the assessment operations below keep their state and last assessment current.
	RetrieveWorkers(ctx context.Context) ([]model.Worker, error)
	RetrieveWorkerByID(ctx context.Context, id string) (model.Worker, error)

	RetrieveTiers(ctx context.Context) ([]model.Tier, error)
	RetrieveTierByID(ctx context.Context, id string) (model.Tier, error)
	// RetrieveTierByPoints returns the tier whose [FromPoint, ToPoint] range contains points.
	RetrieveTierByPoints(ctx context.Context, points int) (model.Tier, error)

	RetrieveBaselines(ctx context.Context) ([]model.Baseline, error)
	RetrieveBaselinesByTierID(ctx context.Context, tierID string) ([]model.Baseline, error)
	RetrieveBaselineByID(ctx context.Context, id string) (model.Baseline, error)

	RetrieveAssets(ctx context.Context) ([]model.Asset, error)
	RetrieveAssetByID(ctx context.Context, id string) (model.Asset, error)

	// RetrieveQuestionsByType returns the questions in display order, each with its predefined answers.
	RetrieveQuestionsByType(ctx context.Context, questionType model.QuestionType) ([]model.Question, error)

	// An assessment groups the launch, shield and threat of one pass over an asset. It is created
	// by InitiateLaunch (or InitiateShield when none exists) and kept current by the operations below.
	RetrieveAssessments(ctx context.Context) ([]model.Assessment, error)
	RetrieveAssessmentsByAssetID(ctx context.Context, assetID string) ([]model.Assessment, error)
	RetrieveAssessmentByID(ctx context.Context, id string) (model.Assessment, error)
	// CreateAssessment atomically creates a new or existing asset assessment. createAsset is true
	// only for AssessmentMode=new; otherwise asset.ID identifies an already seeded asset.
	CreateAssessment(ctx context.Context, assessment model.Assessment, asset model.Asset, createAsset bool) error
	// The Submit...Assessment operations each validate and persist a complete wizard step in one transaction.
	SubmitAssessmentLaunch(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, actor string, attested bool) error
	ReviewAssessmentLaunch(ctx context.Context, assessmentID string, accepted bool, note, actor string) error
	SubmitAssessmentThreat(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, evidences []model.EvidenceSubmission, actor string) error
	FinalizeAssessmentTier(ctx context.Context, assessmentID, overrideTierID, overrideNote, actor string) error
	SubmitAssessmentShield(ctx context.Context, assessmentID string, submissions []model.AnswerSubmission, actor string) error
	SubmitAssessmentBaselines(ctx context.Context, assessmentID string, submissions []model.BaselineSubmission, actor string) error
	RetrieveThreatByID(ctx context.Context, id string) (model.Threat, error)
	RetrieveAssessmentBaselines(ctx context.Context, assessmentID string) ([]model.AssessmentBaseline, error)

	SaveLaunchAnswers(ctx context.Context, launchID string, submissions []model.AnswerSubmission, actor string) error
	SaveThreatAnswers(ctx context.Context, threatID string, submissions []model.AnswerSubmission, actor string) error
	SaveShieldAnswers(ctx context.Context, shieldID string, submissions []model.AnswerSubmission, actor string) error
	// The Save...Evidences operations upsert one evidence per submitted question, which must already be answered.
	SaveLaunchEvidences(ctx context.Context, launchID string, submissions []model.EvidenceSubmission, actor string) error
	SaveThreatEvidences(ctx context.Context, threatID string, submissions []model.EvidenceSubmission, actor string) error
	SaveShieldEvidences(ctx context.Context, shieldID string, submissions []model.EvidenceSubmission, actor string) error
	RetrieveAnswersByLaunchID(ctx context.Context, launchID string) ([]model.UserAnswerDetail, error)
	RetrieveAnswersByShieldID(ctx context.Context, shieldID string) ([]model.UserAnswerDetail, error)
	RetrieveAnswersByThreatID(ctx context.Context, threatID string) ([]model.UserAnswerDetail, error)

	NewLaunch(ctx context.Context, launch model.Launch) error
	// InitiateLaunch atomically replaces any active launch for the asset, inserts launch, creates
	// its assessment (launch.AssetmentID) and makes it the asset's last assessment. The asset must exist.
	InitiateLaunch(ctx context.Context, launch model.Launch) error
	RetrieveLaunches(ctx context.Context) ([]model.Launch, error)
	RetrieveLaunchesByAssetID(ctx context.Context, assetID string) ([]model.Launch, error)
	RetrieveLaunchByID(ctx context.Context, id string) (model.Launch, error)
	UpdateLaunch(ctx context.Context, launch model.Launch) error
	// ValidateLaunchTier atomically validates the launch (the tier must exist) and advances its
	// assessment and asset to pending-shield. UpdateLaunch also keeps the assessment and asset in step with the launch state.
	ValidateLaunchTier(ctx context.Context, launchID, tierID, actor string) error

	NewShield(ctx context.Context, shield model.Shield) error
	// InitiateShield atomically replaces any active shield for the asset, inserts shield and attaches
	// it to its assessment (shield.AssetmentID, created when missing). The asset must exist.
	InitiateShield(ctx context.Context, shield model.Shield) error
	RetrieveShields(ctx context.Context) ([]model.Shield, error)
	RetrieveShieldsByAssetID(ctx context.Context, assetID string) ([]model.Shield, error)
	RetrieveShieldByID(ctx context.Context, id string) (model.Shield, error)
	UpdateShield(ctx context.Context, shield model.Shield) error
	// CompleteShield atomically completes a shield and advances its assessment and asset to shielded.
	CompleteShield(ctx context.Context, shieldID string, score int, actor string) error

	RetrieveLaunchEvidencesByLaunchID(ctx context.Context, launchID string) ([]model.LaunchEvidence, error)
	RetrieveShieldEvidencesByShieldID(ctx context.Context, shieldID string) ([]model.ShieldEvidence, error)
	RetrieveThreatEvidencesByThreatID(ctx context.Context, threatID string) ([]model.ThreatEvidence, error)

	NewActionItem(ctx context.Context, actionItem model.ActionItem) error
	RetrieveActionItems(ctx context.Context) ([]model.ActionItem, error)
	RetrieveActionItemsByBaselineID(ctx context.Context, baselineID string) ([]model.ActionItem, error)
	RetrieveActionItemsByAssessmentID(ctx context.Context, assessmentID string) ([]model.ActionItem, error)
	RetrieveActionItemByID(ctx context.Context, id string) (model.ActionItem, error)
	UpdateActionItem(ctx context.Context, actionItem model.ActionItem) error
}
