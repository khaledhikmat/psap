package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/data"
)

type apiFileConfig struct{ file string }

func (c apiFileConfig) SQLiteFile() string { return c.file }

type testAPI struct {
	t      *testing.T
	router *gin.Engine
}

func newTestAPI(t *testing.T) (*testAPI, data.IService) {
	t.Helper()
	datasvc := data.NewSQLLite(context.Background(), apiFileConfig{filepath.Join(t.TempDir(), "api.db")})
	if datasvc == nil {
		t.Fatal("unable to open database")
	}
	t.Cleanup(datasvc.Finalize)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	(&Controller{DataSvc: datasvc}).Routes(router.Group(ContextRoot))
	return &testAPI{t: t, router: router}, datasvc
}

func (a *testAPI) do(method, path string, value any) *httptest.ResponseRecorder {
	a.t.Helper()
	var body bytes.Buffer
	if value != nil {
		if err := json.NewEncoder(&body).Encode(value); err != nil {
			a.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, ContextRoot+path, &body)
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	a.router.ServeHTTP(recorder, req)
	return recorder
}

func (a *testAPI) expect(want int, method, path string, value any) *httptest.ResponseRecorder {
	a.t.Helper()
	recorder := a.do(method, path, value)
	if recorder.Code != want {
		a.t.Fatalf("%s %s = %d, want %d: %s", method, path, recorder.Code, want, recorder.Body.String())
	}
	return recorder
}

// answersFor selects the answer at index in every question of the list (the last answer when
// the question has fewer).
func answersFor(questions []model.Question, index int) []model.AnswerSubmission {
	submissions := make([]model.AnswerSubmission, 0, len(questions))
	for _, q := range questions {
		i := index
		if i >= len(q.Answers) {
			i = len(q.Answers) - 1
		}
		submissions = append(submissions, model.AnswerSubmission{QuestionID: q.ID, AnswerIDs: []string{q.Answers[i].ID}})
	}
	return submissions
}

func TestLaunchAndShieldEndpointsUseDataServiceOnly(t *testing.T) {
	ctx := context.Background()
	api, datasvc := newTestAPI(t)

	var launch model.Launch
	created := api.expect(http.StatusCreated, http.MethodPost, "/launches", map[string]string{"assetId": "asset-hq-dc", "actor": "worker-owner-1"})
	if err := json.Unmarshal(created.Body.Bytes(), &launch); err != nil {
		t.Fatal(err)
	}
	if launch.State != model.WaitingForAnswersLaunchState || launch.AssetmentID == "" || launch.CreatedBy != "worker-owner-1" {
		t.Fatalf("created launch = %+v", launch)
	}

	launchQuestions, err := datasvc.RetrieveQuestionsByType(ctx, model.LaunchQuestionType)
	if err != nil || len(launchQuestions) != 8 {
		t.Fatalf("launch questions = %d, err = %v", len(launchQuestions), err)
	}
	// The highest answer everywhere scores 5.00 in the weighted questions: Tier 1.
	highest := answersFor(launchQuestions, 4)
	finalized := api.expect(http.StatusOK, http.MethodPost, "/launches/"+launch.ID+"/finalize-answers",
		map[string]any{"answers": highest, "actor": "worker-owner-1"})
	var finalizedBody struct {
		TierID string `json:"tierId"`
	}
	if err := json.Unmarshal(finalized.Body.Bytes(), &finalizedBody); err != nil || finalizedBody.TierID != "tier-1" {
		t.Fatalf("finalize body = %s, err = %v", finalized.Body.String(), err)
	}
	launch, err = datasvc.RetrieveLaunchByID(ctx, launch.ID)
	if err != nil || launch.State != model.WaitingForTierApprovalLaunchState || launch.TierID == nil || *launch.TierID != "tier-1" {
		t.Fatalf("launch after finalize = %+v, err = %v", launch, err)
	}

	// The reviewer lowers the answers while the launch waits for approval.
	lowest := answersFor(launchQuestions, 0)
	api.expect(http.StatusOK, http.MethodPost, "/launches/"+launch.ID+"/revise-answers",
		map[string]any{"answers": lowest, "actor": "worker-manager-1"})
	launch, _ = datasvc.RetrieveLaunchByID(ctx, launch.ID)
	if launch.TierID == nil || *launch.TierID != "tier-4" {
		t.Fatalf("tier after revision = %v", launch.TierID)
	}
	saved, err := datasvc.RetrieveAnswersByLaunchID(ctx, launch.ID)
	if err != nil || len(saved) != 8 || saved[0].SubmittedBy != "worker-manager-1" {
		t.Fatalf("answers after revision = %+v, err = %v", saved, err)
	}

	api.expect(http.StatusBadRequest, http.MethodPost, "/launches/"+launch.ID+"/validate-tier",
		map[string]string{"tierId": "tier-9"})
	validated := api.expect(http.StatusOK, http.MethodPost, "/launches/"+launch.ID+"/validate-tier",
		map[string]string{"tierId": "non-tier", "actor": "worker-manager-1"})
	var validatedBody struct {
		ShieldID string `json:"shieldId"`
	}
	if err := json.Unmarshal(validated.Body.Bytes(), &validatedBody); err != nil || validatedBody.ShieldID == "" {
		t.Fatalf("validate body = %s, err = %v", validated.Body.String(), err)
	}
	launch, _ = datasvc.RetrieveLaunchByID(ctx, launch.ID)
	if launch.State != model.TierValidatedLaunchState || launch.TierID == nil || *launch.TierID != "non-tier" {
		t.Fatalf("launch after validation = %+v", launch)
	}

	shield, err := datasvc.RetrieveShieldByID(ctx, validatedBody.ShieldID)
	if err != nil || shield.State != model.WaitingForAnswersShieldState || shield.AssetmentID != launch.AssetmentID {
		t.Fatalf("shield = %+v, err = %v", shield, err)
	}

	shieldQuestions, err := datasvc.RetrieveQuestionsByType(ctx, model.ShieldQuestionType)
	if err != nil || len(shieldQuestions) != 9 {
		t.Fatalf("shield questions = %d, err = %v", len(shieldQuestions), err)
	}
	// A shield cannot be finalized with unanswered questions.
	api.expect(http.StatusBadRequest, http.MethodPost, "/shields/"+shield.ID+"/finalize-answers",
		map[string]any{"answers": answersFor(shieldQuestions[:3], 1)})
	api.expect(http.StatusOK, http.MethodPost, "/shields/"+shield.ID+"/finalize-answers",
		map[string]any{"answers": answersFor(shieldQuestions, 1), "actor": "worker-manager-1"})

	// SHIELD evidence is no longer required by the streamlined workflow. Keep the legacy
	// endpoint compatible: an empty evidence payload may finalize the completed answer set.
	api.expect(http.StatusOK, http.MethodPost, "/shields/"+shield.ID+"/finalize-evidences",
		map[string]any{"evidences": []model.EvidenceSubmission{}, "actor": "worker-manager-1"})
	shield, err = datasvc.RetrieveShieldByID(ctx, shield.ID)
	if err != nil || shield.State != model.CompletedShieldState || shield.Score != 18 {
		t.Fatalf("shield after finalize = %+v, err = %v", shield, err)
	}
	assessment, err := datasvc.RetrieveAssessmentByID(ctx, launch.AssetmentID)
	if err != nil || assessment.State != model.ShieldedAssessmentState || assessment.TierID == nil || *assessment.TierID != "non-tier" || assessment.CompletedAt == nil {
		t.Fatalf("assessment after shield = %+v, err = %v", assessment, err)
	}
	if asset, err := datasvc.RetrieveAssetByID(ctx, "asset-hq-dc"); err != nil || asset.State != model.ShieldedAssetState {
		t.Fatalf("asset after shield = %+v, err = %v", asset, err)
	}
}

func TestInitiatingAgainCancelsTheLaunchInProgress(t *testing.T) {
	ctx := context.Background()
	api, datasvc := newTestAPI(t)

	api.expect(http.StatusCreated, http.MethodPost, "/launches", map[string]string{"assetId": "asset-rd-lab"})
	api.expect(http.StatusCreated, http.MethodPost, "/launches", map[string]string{"assetId": "asset-rd-lab"})
	api.expect(http.StatusBadRequest, http.MethodPost, "/launches", map[string]string{})

	launches, err := datasvc.RetrieveLaunchesByAssetID(ctx, "asset-rd-lab")
	if err != nil || len(launches) != 2 {
		t.Fatalf("launches = %v, err = %v", launches, err)
	}
	if launches[0].State != model.CancelledLaunchState || launches[1].State != model.WaitingForAnswersLaunchState {
		t.Fatalf("states = %s, %s", launches[0].State, launches[1].State)
	}
	api.expect(http.StatusConflict, http.MethodPost, "/launches/"+launches[0].ID+"/finalize-answers", map[string]any{})
	api.expect(http.StatusNotFound, http.MethodGet, "/launches/missing", nil)
}

func TestInvalidAnswersAreRejected(t *testing.T) {
	ctx := context.Background()
	api, datasvc := newTestAPI(t)
	launchQuestions, err := datasvc.RetrieveQuestionsByType(ctx, model.LaunchQuestionType)
	if err != nil {
		t.Fatal(err)
	}
	var launch model.Launch
	body := api.expect(http.StatusCreated, http.MethodPost, "/launches", map[string]string{"assetId": "asset-hq-dc"}).Body.Bytes()
	if err := json.Unmarshal(body, &launch); err != nil {
		t.Fatal(err)
	}

	assetType := launchQuestions[2]
	roomFunction := launchQuestions[0]
	for name, submission := range map[string]model.AnswerSubmission{
		"unknown question":       {QuestionID: "launch-nope", AnswerIDs: []string{"x"}},
		"answer of another":      {QuestionID: assetType.ID, AnswerIDs: []string{launchQuestions[3].Answers[0].ID}},
		"no answer":              {QuestionID: assetType.ID},
		"several for one answer": {QuestionID: assetType.ID, AnswerIDs: []string{assetType.Answers[0].ID, assetType.Answers[1].ID}},
		"duplicate selection":    {QuestionID: roomFunction.ID, AnswerIDs: []string{roomFunction.Answers[0].ID, roomFunction.Answers[0].ID}},
	} {
		recorder := api.do(http.MethodPost, "/launches/"+launch.ID+"/submit-answers", map[string]any{"answers": []model.AnswerSubmission{submission}})
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, body = %s", name, recorder.Code, recorder.Body.String())
		}
	}

	// A multi-select question takes several answers, and repeating a submission changes nothing.
	multi := []model.AnswerSubmission{{QuestionID: roomFunction.ID, AnswerIDs: []string{roomFunction.Answers[0].ID, roomFunction.Answers[2].ID}}}
	api.expect(http.StatusOK, http.MethodPost, "/launches/"+launch.ID+"/submit-answers", map[string]any{"answers": multi})
	api.expect(http.StatusOK, http.MethodPost, "/launches/"+launch.ID+"/submit-answers", map[string]any{"answers": multi})
	saved, err := datasvc.RetrieveAnswersByLaunchID(ctx, launch.ID)
	if err != nil || len(saved) != 2 {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
}

func TestListQuestionsIncludesAnswers(t *testing.T) {
	api, _ := newTestAPI(t)
	var questions []model.Question
	if err := json.Unmarshal(api.expect(http.StatusOK, http.MethodGet, "/questions?type=shield", nil).Body.Bytes(), &questions); err != nil {
		t.Fatal(err)
	}
	if len(questions) != 9 || len(questions[0].Answers) != 5 || questions[0].EvidenceRequired {
		t.Fatalf("shield questions = %+v", questions)
	}
	api.expect(http.StatusBadRequest, http.MethodGet, "/questions?type=nope", nil)
}

func TestReferenceAndAssessmentEndpointsAreReadOnly(t *testing.T) {
	api, _ := newTestAPI(t)

	var assets []model.Asset
	if err := json.Unmarshal(api.expect(http.StatusOK, http.MethodGet, "/assets", nil).Body.Bytes(), &assets); err != nil || len(assets) != 2 {
		t.Fatalf("assets = %+v, err = %v", assets, err)
	}
	for _, path := range []string{"/workers", "/tiers", "/baselines", "/baselines?tierId=tier-2", "/assessments", "/assets/asset-hq-dc", "/tiers/tier-1", "/workers/worker-admin-1"} {
		api.expect(http.StatusOK, http.MethodGet, path, nil)
	}
	for _, path := range []string{"/assets/missing", "/tiers/missing", "/workers/missing", "/baselines/missing", "/assessments/missing"} {
		api.expect(http.StatusNotFound, http.MethodGet, path, nil)
	}
	// There is no way to create or change reference data.
	for _, path := range []string{"/assets", "/tiers", "/workers", "/baselines"} {
		if got := api.do(http.MethodPost, path, map[string]string{}).Code; got != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, got)
		}
	}

	api.expect(http.StatusNotFound, http.MethodPost, "/launches", map[string]string{"assetId": "missing"})
	api.expect(http.StatusNotFound, http.MethodPost, "/shields", map[string]string{"assetId": "missing"})
}

func TestLaunchCreatesAnAssessmentTheAPILists(t *testing.T) {
	api, _ := newTestAPI(t)
	var launch model.Launch
	if err := json.Unmarshal(api.expect(http.StatusCreated, http.MethodPost, "/launches", map[string]string{"assetId": "asset-rd-lab"}).Body.Bytes(), &launch); err != nil {
		t.Fatal(err)
	}

	var assessments []model.Assessment
	if err := json.Unmarshal(api.expect(http.StatusOK, http.MethodGet, "/assessments?assetId=asset-rd-lab", nil).Body.Bytes(), &assessments); err != nil {
		t.Fatal(err)
	}
	if len(assessments) != 1 || assessments[0].ID != launch.AssetmentID || assessments[0].State != model.PendingLaunchAssessmentState || assessments[0].StartedAt == nil {
		t.Fatalf("assessments = %+v", assessments)
	}
	var asset model.Asset
	if err := json.Unmarshal(api.expect(http.StatusOK, http.MethodGet, "/assets/asset-rd-lab", nil).Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	if asset.LastAssessmentID == nil || *asset.LastAssessmentID != launch.AssetmentID {
		t.Fatalf("asset = %+v", asset)
	}
}

func TestAggregateAssessmentWorkflow(t *testing.T) {
	ctx := context.Background()
	api, datasvc := newTestAPI(t)

	var assessment model.Assessment
	created := api.expect(http.StatusCreated, http.MethodPost, "/assessments", map[string]any{
		"mode": "existing", "assetId": "asset-hq-dc", "actor": "worker-owner-1",
	})
	if err := json.Unmarshal(created.Body.Bytes(), &assessment); err != nil {
		t.Fatal(err)
	}
	if assessment.State != model.PendingLaunchAssessmentState || assessment.Mode != model.ExistingAssetAssessmentMode {
		t.Fatalf("created assessment = %+v", assessment)
	}

	launchQuestions, err := datasvc.RetrieveQuestionsByType(ctx, model.LaunchQuestionType)
	if err != nil {
		t.Fatal(err)
	}
	highLaunch := answersFor(launchQuestions, 4)
	api.expect(http.StatusBadRequest, http.MethodPost, "/assessments/"+assessment.ID+"/launch", map[string]any{
		"answers": highLaunch, "actor": "worker-owner-1",
	}) // attestation required
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/launch", map[string]any{
		"answers": highLaunch, "attested": true, "actor": "worker-owner-1",
	})
	api.expect(http.StatusBadRequest, http.MethodPost, "/assessments/"+assessment.ID+"/launch-review", map[string]any{
		"accepted": false, "actor": "worker-reviewer-1",
	})
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/launch-review", map[string]any{
		"accepted": false, "note": "Attach the recovery plan reference", "actor": "worker-reviewer-1",
	})
	returned, _ := datasvc.RetrieveAssessmentByID(ctx, assessment.ID)
	if returned.State != model.LaunchChangesRequestedAssessmentState {
		t.Fatalf("returned state = %s", returned.State)
	}

	// The owner resubmits the complete aggregate and the assessor then accepts it.
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/launch", map[string]any{
		"answers": highLaunch, "attested": true, "actor": "worker-owner-1",
	})
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/launch-review", map[string]any{
		"accepted": true, "actor": "worker-reviewer-1",
	})

	threatQuestions, err := datasvc.RetrieveQuestionsByType(ctx, model.ThreatQuestionType)
	if err != nil {
		t.Fatal(err)
	}
	threatAnswers := answersFor(threatQuestions, 4)
	threatEvidence := []model.EvidenceSubmission{}
	for _, q := range threatQuestions {
		threatEvidence = append(threatEvidence, model.EvidenceSubmission{QuestionID: q.ID, Description: "verified", URL: "https://example.test/e"})
	}
	api.expect(http.StatusBadRequest, http.MethodPost, "/assessments/"+assessment.ID+"/threat", map[string]any{
		"answers": threatAnswers, "evidences": threatEvidence[:2], "actor": "worker-reviewer-1",
	})
	body := api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/threat", map[string]any{
		"answers": threatAnswers, "evidences": threatEvidence, "actor": "worker-reviewer-1",
	})
	if err := json.Unmarshal(body.Body.Bytes(), &assessment); err != nil {
		t.Fatal(err)
	}
	if assessment.State != model.PendingTierAssessmentState || assessment.LaunchScore != 5 || assessment.ThreatScore != 5 || assessment.TierScore != 5 || assessment.CalculatedTierID == nil || *assessment.CalculatedTierID != "tier-1" {
		t.Fatalf("assessment at tier = %+v", assessment)
	}
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/tier", map[string]any{"note": "Documented pilot exception", "actor": "worker-reviewer-1"})
	atBaseline, _ := datasvc.RetrieveAssessmentByID(ctx, assessment.ID)
	if atBaseline.State != model.PendingBaselineAssessmentState || atBaseline.ShieldID != nil || atBaseline.RequiresShield {
		t.Fatalf("first assessment should skip shield: %+v", atBaseline)
	}
	baselines, err := datasvc.RetrieveBaselinesByTierID(ctx, "tier-1")
	if err != nil {
		t.Fatal(err)
	}
	decisions := []model.BaselineSubmission{}
	for i, b := range baselines {
		d := model.BaselineSubmission{BaselineID: b.ID, Disposition: model.BaselineMet}
		if i == 0 {
			d.Disposition = model.BaselineGap
			d.Note = "Install rated lock"
		}
		decisions = append(decisions, d)
	}
	api.expect(http.StatusOK, http.MethodPost, "/assessments/"+assessment.ID+"/baseline", map[string]any{
		"decisions": decisions, "actor": "worker-reviewer-1",
	})

	completed, _ := datasvc.RetrieveAssessmentByID(ctx, assessment.ID)
	if completed.State != model.CompletedAssessmentState || completed.CompletedAt == nil || completed.Result == nil {
		t.Fatalf("completed = %+v", completed)
	}
	if decisions, _ := datasvc.RetrieveAssessmentBaselines(ctx, assessment.ID); len(decisions) != len(baselines) {
		t.Fatalf("baseline decisions = %d", len(decisions))
	}
	if items, _ := datasvc.RetrieveActionItemsByAssessmentID(ctx, assessment.ID); len(items) != 1 || items[0].State != model.GapActionItemState {
		t.Fatalf("action items = %+v", items)
	}

	var detail assessmentDetail
	if err := json.Unmarshal(api.expect(http.StatusOK, http.MethodGet, "/assessments/"+assessment.ID+"/detail", nil).Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Threat == nil || len(detail.ThreatAnswers) != 4 || len(detail.ThreatEvidences) != 4 || detail.Shield != nil || len(detail.ActionItems) != 1 {
		t.Fatalf("detail = %+v", detail)
	}

	// Once the asset has a previous completed assessment, a new assessment requires SHIELD.
	var reassessment model.Assessment
	created = api.expect(http.StatusCreated, http.MethodPost, "/assessments", map[string]any{
		"mode": "existing", "assetId": "asset-hq-dc", "actor": "worker-owner-1",
	})
	if err := json.Unmarshal(created.Body.Bytes(), &reassessment); err != nil {
		t.Fatal(err)
	}
	if !reassessment.RequiresShield {
		t.Fatal("second assessment for the asset must require SHIELD")
	}
}

func TestNewAssessmentSkipsShield(t *testing.T) {
	ctx := context.Background()
	api, datasvc := newTestAPI(t)
	var assessment model.Assessment
	body := api.expect(http.StatusCreated, http.MethodPost, "/assessments", map[string]any{
		"mode": "new", "actor": "worker-owner-1",
		"asset": map[string]string{"name": "New Secure Room", "campus": "HQ", "businessOwnerId": "worker-owner-1", "businessManagerId": "worker-manager-1"},
	}).Body.Bytes()
	if err := json.Unmarshal(body, &assessment); err != nil {
		t.Fatal(err)
	}
	if assessment.AssetID == "" {
		t.Fatal("new assessment has no asset")
	}
	asset, err := datasvc.RetrieveAssetByID(ctx, assessment.AssetID)
	if err != nil || asset.Name != "New Secure Room" {
		t.Fatalf("new asset = %+v, err = %v", asset, err)
	}
}
