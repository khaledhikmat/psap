package data

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/khaledhikmat/psap/model"
)

type fileConfig struct{ file string }

func (c fileConfig) SQLiteFile() string { return c.file }

func newTestService(t *testing.T) IService {
	t.Helper()
	svc := NewSQLLite(context.Background(), fileConfig{filepath.Join(t.TempDir(), "test.db")})
	if svc == nil {
		t.Fatal("unable to open database")
	}
	t.Cleanup(svc.Finalize)
	return svc
}

func TestSeededQuestionsComeWithAnswersInOrder(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for questionType, want := range map[model.QuestionType]int{model.LaunchQuestionType: 8, model.ShieldQuestionType: 9, model.ThreatQuestionType: 4} {
		questions, err := svc.RetrieveQuestionsByType(ctx, questionType)
		if err != nil || len(questions) != want {
			t.Fatalf("%s questions = %d, err = %v", questionType, len(questions), err)
		}
		for i, q := range questions {
			if q.DisplayOrder != i+1 || len(q.Answers) == 0 {
				t.Fatalf("%s question %d = %+v", questionType, i, q)
			}
			for j, a := range q.Answers {
				if a.QuestionID != q.ID || a.DisplayOrder != j+1 {
					t.Fatalf("answer %d of %s = %+v", j, q.ID, a)
				}
			}
		}
	}
}

func TestSaveAnswersReplacesTheSelectionAndScores(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	questions, err := svc.RetrieveQuestionsByType(ctx, model.LaunchQuestionType)
	if err != nil {
		t.Fatal(err)
	}
	roomFunction, assetType := questions[0], questions[2]

	save := func(actor string, subs ...model.AnswerSubmission) {
		t.Helper()
		if err := svc.SaveLaunchAnswers(ctx, "launch-1", subs, actor); err != nil {
			t.Fatal(err)
		}
	}
	save("owner",
		model.AnswerSubmission{QuestionID: roomFunction.ID, AnswerIDs: []string{roomFunction.Answers[0].ID, roomFunction.Answers[1].ID}},
		model.AnswerSubmission{QuestionID: assetType.ID, AnswerIDs: []string{assetType.Answers[4].ID}})
	save("manager", model.AnswerSubmission{QuestionID: roomFunction.ID, AnswerIDs: []string{roomFunction.Answers[1].ID, roomFunction.Answers[2].ID}})

	saved, err := svc.RetrieveAnswersByLaunchID(ctx, "launch-1")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range saved {
		got[d.AnswerID] = d.SubmittedBy
	}
	want := map[string]string{
		roomFunction.Answers[1].ID: "owner", // kept, so still the owner's
		roomFunction.Answers[2].ID: "manager",
		assetType.Answers[4].ID:    "owner",
	}
	if len(got) != len(want) {
		t.Fatalf("saved answers = %v, want %v", got, want)
	}
	for id, by := range want {
		if got[id] != by {
			t.Errorf("answer %s submitted by %q, want %q", id, got[id], by)
		}
	}
	// Only the asset type answer is weighted: 5 x 0.20.
	if d := saved[len(saved)-1]; d.QuestionWeightType != model.CoefficientWeightType || d.AnswerWeight != 5 || d.QuestionWeight != 0.20 {
		t.Errorf("asset type detail = %+v", d)
	}
	if saved[0].QuestionID != roomFunction.ID || saved[len(saved)-1].QuestionID != assetType.ID {
		t.Errorf("answers are not in question order: %+v", saved)
	}

	bad := []model.AnswerSubmission{{QuestionID: assetType.ID, AnswerIDs: []string{roomFunction.Answers[0].ID}}}
	if err := svc.SaveLaunchAnswers(ctx, "launch-1", bad, "owner"); !errors.Is(err, ErrInvalid) {
		t.Errorf("foreign answer: err = %v, want ErrInvalid", err)
	}
}

func TestThreatAnswersAndEvidence(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	questions, err := svc.RetrieveQuestionsByType(ctx, model.ThreatQuestionType)
	if err != nil {
		t.Fatal(err)
	}
	q := questions[0]

	evidence := []model.EvidenceSubmission{{QuestionID: q.ID, Description: "report", URL: "https://example.test"}}
	if err := svc.SaveThreatEvidences(ctx, "threat-1", evidence, "assessor"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("evidence before an answer: err = %v, want ErrInvalid", err)
	}
	if err := svc.SaveThreatAnswers(ctx, "threat-1", []model.AnswerSubmission{{QuestionID: q.ID, AnswerIDs: []string{q.Answers[1].ID}}}, "assessor"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second save updates the first
		if err := svc.SaveThreatEvidences(ctx, "threat-1", evidence, "assessor"); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := svc.RetrieveThreatEvidencesByThreatID(ctx, "threat-1")
	if err != nil || len(saved) != 1 || saved[0].ThreatID != "threat-1" {
		t.Fatalf("evidences = %+v, err = %v", saved, err)
	}
	if saved[0].Desc == nil || *saved[0].Desc != "report" || saved[0].URL == nil || *saved[0].URL != "https://example.test" {
		t.Fatalf("saved evidence = %+v", saved[0])
	}
	if other, _ := svc.RetrieveLaunchEvidencesByLaunchID(ctx, "threat-1"); len(other) != 0 {
		t.Errorf("threat evidence listed for a launch: %+v", other)
	}

	shieldQuestions, _ := svc.RetrieveQuestionsByType(ctx, model.ShieldQuestionType)
	wrongType := []model.EvidenceSubmission{{QuestionID: shieldQuestions[0].ID, Description: "x"}}
	if err := svc.SaveThreatEvidences(ctx, "threat-1", wrongType, "assessor"); !errors.Is(err, ErrInvalid) {
		t.Errorf("shield question on a threat: err = %v, want ErrInvalid", err)
	}
}

func TestLaunchLifecycle(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	first := model.Launch{ID: "launch-1", AssetID: "asset-hq-dc", CreatedBy: "owner"}
	if err := svc.InitiateLaunch(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := svc.InitiateLaunch(ctx, first); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate launch: err = %v, want ErrAlreadyExists", err)
	}
	if err := svc.ValidateLaunchTier(ctx, "launch-1", "", "manager"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("validate while waiting for answers: err = %v, want ErrInvalidState", err)
	}

	launch, _ := svc.RetrieveLaunchByID(ctx, "launch-1")
	launch.State = model.WaitingForTierApprovalLaunchState
	if err := svc.UpdateLaunch(ctx, launch); err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateLaunchTier(ctx, "launch-1", "", "manager"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("validate without a tier: err = %v, want ErrInvalidState", err)
	}
	if err := svc.ValidateLaunchTier(ctx, "launch-1", "tier-9", "manager"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("validate with an unknown tier: err = %v, want ErrNotFound", err)
	}
	if err := svc.ValidateLaunchTier(ctx, "launch-1", "tier-2", "manager"); err != nil {
		t.Fatal(err)
	}
	launch, _ = svc.RetrieveLaunchByID(ctx, "launch-1")
	if launch.State != model.TierValidatedLaunchState || launch.TierID == nil || *launch.TierID != "tier-2" || launch.UpdatedBy != "manager" {
		t.Fatalf("validated launch = %+v", launch)
	}

	// A validated launch is finished, so a new one does not cancel it.
	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-2", AssetID: "asset-hq-dc"}); err != nil {
		t.Fatal(err)
	}
	launch, _ = svc.RetrieveLaunchByID(ctx, "launch-1")
	if launch.State != model.TierValidatedLaunchState {
		t.Errorf("validated launch became %s", launch.State)
	}
	if _, err := svc.RetrieveLaunchByID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing launch: err = %v, want ErrNotFound", err)
	}
}

func TestSeededReferenceData(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	if workers, err := svc.RetrieveWorkers(ctx); err != nil || len(workers) != 6 {
		t.Fatalf("workers = %d, err = %v", len(workers), err)
	}
	if _, err := svc.RetrieveWorkerByID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing worker: err = %v, want ErrNotFound", err)
	}
	if tiers, err := svc.RetrieveTiers(ctx); err != nil || len(tiers) != 5 {
		t.Fatalf("tiers = %d, err = %v", len(tiers), err)
	}
	for points, want := range map[int]string{500: "tier-1", 400: "tier-1", 399: "tier-2", 200: "tier-3", 199: "tier-4", 0: "tier-4"} {
		tier, err := svc.RetrieveTierByPoints(ctx, points)
		if err != nil || tier.ID != want {
			t.Errorf("tier for %d points = %q, err = %v, want %s", points, tier.ID, err, want)
		}
	}
	if _, err := svc.RetrieveTierByPoints(ctx, 501); !errors.Is(err, ErrNotFound) {
		t.Errorf("501 points: err = %v, want ErrNotFound", err)
	}
	baselines, err := svc.RetrieveBaselinesByTierID(ctx, "tier-1")
	if err != nil || len(baselines) != 8 {
		t.Fatalf("tier 1 baselines = %d, err = %v", len(baselines), err)
	}
	if one, err := svc.RetrieveBaselineByID(ctx, baselines[0].ID); err != nil || one.TierID != "tier-1" {
		t.Errorf("baseline by ID = %+v, err = %v", one, err)
	}
	assets, err := svc.RetrieveAssets(ctx)
	if err != nil || len(assets) != 2 || assets[0].BusinessOwnerID == nil {
		t.Fatalf("assets = %+v, err = %v", assets, err)
	}
	if _, err := svc.RetrieveAssetByID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing asset: err = %v, want ErrNotFound", err)
	}
}

func TestAssessmentFollowsLaunchAndShield(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	const assetID = "asset-hq-dc"

	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-x", AssetID: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("launch for a missing asset: err = %v, want ErrNotFound", err)
	}
	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-1", AssetID: assetID, CreatedBy: "owner"}); err != nil {
		t.Fatal(err)
	}
	launch, _ := svc.RetrieveLaunchByID(ctx, "launch-1")
	assessment, err := svc.RetrieveAssessmentByID(ctx, launch.AssetmentID)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.State != model.PendingLaunchAssessmentState || assessment.AssetID != assetID ||
		assessment.LaunchID == nil || *assessment.LaunchID != "launch-1" || assessment.StartedAt == nil || assessment.CompletedAt != nil {
		t.Fatalf("new assessment = %+v", assessment)
	}
	if asset, _ := svc.RetrieveAssetByID(ctx, assetID); asset.LastAssessmentID == nil || *asset.LastAssessmentID != assessment.ID || asset.State != model.PendingLaunchAssetState {
		t.Fatalf("asset after initiate = %+v", asset)
	}

	// Finalizing the answers (an UpdateLaunch) moves the assessment and asset along.
	tier := "tier-3"
	launch.State, launch.TierID = model.WaitingForTierApprovalLaunchState, &tier
	if err := svc.UpdateLaunch(ctx, launch); err != nil {
		t.Fatal(err)
	}
	assessment, _ = svc.RetrieveAssessmentByID(ctx, assessment.ID)
	if asset, _ := svc.RetrieveAssetByID(ctx, assetID); assessment.State != model.PendingTierValidationAssessmentState || asset.State != model.PendingTierValidationAssetState {
		t.Fatalf("after finalize: assessment %s, asset %s", assessment.State, asset.State)
	}

	if err := svc.ValidateLaunchTier(ctx, "launch-1", "tier-2", "manager"); err != nil {
		t.Fatal(err)
	}
	assessment, _ = svc.RetrieveAssessmentByID(ctx, assessment.ID)
	if asset, _ := svc.RetrieveAssetByID(ctx, assetID); assessment.State != model.PendingShieldAssessmentState || asset.State != model.PendingShieldAssetState ||
		assessment.TierID == nil || *assessment.TierID != "tier-2" {
		t.Fatalf("after validation: assessment %+v, asset %s", assessment, asset.State)
	}

	if err := svc.InitiateShield(ctx, model.Shield{ID: "shield-1", AssetID: assetID, AssetmentID: assessment.ID}); err != nil {
		t.Fatal(err)
	}
	assessment, _ = svc.RetrieveAssessmentByID(ctx, assessment.ID)
	if assessment.ShieldID == nil || *assessment.ShieldID != "shield-1" {
		t.Fatalf("assessment after shield = %+v", assessment)
	}
	shield, _ := svc.RetrieveShieldByID(ctx, "shield-1")
	shield.State = model.WaitingForEvidencesShieldState
	if err := svc.UpdateShield(ctx, shield); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteShield(ctx, "shield-1", 22, "manager"); err != nil {
		t.Fatal(err)
	}
	assessment, _ = svc.RetrieveAssessmentByID(ctx, assessment.ID)
	if asset, _ := svc.RetrieveAssetByID(ctx, assetID); assessment.State != model.ShieldedAssessmentState || assessment.CompletedAt == nil || asset.State != model.ShieldedAssetState {
		t.Fatalf("after completion: assessment %+v, asset %s", assessment, asset.State)
	}

	// A reassessment is a new assessment; the old one keeps its record.
	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-2", AssetID: assetID}); err != nil {
		t.Fatal(err)
	}
	assessments, err := svc.RetrieveAssessmentsByAssetID(ctx, assetID)
	if err != nil || len(assessments) != 2 || assessments[0].State != model.ShieldedAssessmentState || assessments[1].State != model.PendingLaunchAssessmentState {
		t.Fatalf("assessments = %+v, err = %v", assessments, err)
	}
	// Replacing that launch cancels its unfinished assessment.
	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-3", AssetID: assetID}); err != nil {
		t.Fatal(err)
	}
	assessments, _ = svc.RetrieveAssessmentsByAssetID(ctx, assetID)
	if len(assessments) != 3 || assessments[1].State != model.CancelledAssessmentState || assessments[2].State != model.PendingLaunchAssessmentState {
		t.Fatalf("assessments after replacement = %+v", assessments)
	}
	if all, _ := svc.RetrieveAssessments(ctx); len(all) != 3 {
		t.Errorf("all assessments = %d, want 3", len(all))
	}
}

func TestShieldWithoutAssessmentCreatesOne(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if err := svc.InitiateShield(ctx, model.Shield{ID: "shield-1", AssetID: "asset-rd-lab"}); err != nil {
		t.Fatal(err)
	}
	shield, _ := svc.RetrieveShieldByID(ctx, "shield-1")
	assessment, err := svc.RetrieveAssessmentByID(ctx, shield.AssetmentID)
	if err != nil || assessment.State != model.PendingShieldAssessmentState || assessment.ShieldID == nil {
		t.Fatalf("assessment = %+v, err = %v", assessment, err)
	}
	other := model.Shield{ID: "shield-2", AssetID: "asset-hq-dc", AssetmentID: assessment.ID}
	if err := svc.InitiateShield(ctx, other); !errors.Is(err, ErrInvalidState) {
		t.Errorf("shield on another asset's assessment: err = %v, want ErrInvalidState", err)
	}
}

func TestLaunchEvidenceHasItsOwnTable(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if err := svc.InitiateLaunch(ctx, model.Launch{ID: "launch-1", AssetID: "asset-hq-dc"}); err != nil {
		t.Fatal(err)
	}
	questions, _ := svc.RetrieveQuestionsByType(ctx, model.LaunchQuestionType)
	q := questions[2]
	evidence := []model.EvidenceSubmission{{QuestionID: q.ID, Description: "inventory", URL: "https://example.test/inv"}}
	if err := svc.SaveLaunchEvidences(ctx, "launch-1", evidence, "owner"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("evidence before an answer: err = %v, want ErrInvalid", err)
	}
	if err := svc.SaveLaunchAnswers(ctx, "launch-1", []model.AnswerSubmission{{QuestionID: q.ID, AnswerIDs: []string{q.Answers[0].ID}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveLaunchEvidences(ctx, "launch-1", evidence, "owner"); err != nil {
		t.Fatal(err)
	}
	evidence[0].Description = "updated"
	if err := svc.SaveLaunchEvidences(ctx, "launch-1", evidence, "manager"); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.RetrieveLaunchEvidencesByLaunchID(ctx, "launch-1")
	if err != nil || len(saved) != 1 || *saved[0].Desc != "updated" || saved[0].SubmittedBy != "manager" || saved[0].CreatedBy != "owner" {
		t.Fatalf("launch evidences = %+v, err = %v", saved, err)
	}
	if shield, _ := svc.RetrieveShieldEvidencesByShieldID(ctx, "launch-1"); len(shield) != 0 {
		t.Errorf("launch evidence listed for a shield: %+v", shield)
	}
	if err := svc.SaveLaunchEvidences(ctx, "missing", evidence, "owner"); !errors.Is(err, ErrNotFound) {
		t.Errorf("evidence for a missing launch: err = %v, want ErrNotFound", err)
	}
}
