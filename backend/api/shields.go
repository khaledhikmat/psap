package api

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/utils/answers"
)

func (c *Controller) listShields(ctx *gin.Context) {
	var (
		result []model.Shield
		err    error
	)
	if assetID := ctx.Query("assetId"); assetID != "" {
		result, err = c.DataSvc.RetrieveShieldsByAssetID(ctx, assetID)
	} else {
		result, err = c.DataSvc.RetrieveShields(ctx)
	}
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

func (c *Controller) showShield(ctx *gin.Context) {
	shield, ok := c.loadShield(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	ctx.JSON(http.StatusOK, shield)
}

func (c *Controller) listShieldAnswers(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveAnswersByShieldID(ctx, ctx.Param("id"))
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

func (c *Controller) listShieldEvidences(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveShieldEvidencesByShieldID(ctx, ctx.Param("id"))
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

type initiateShieldRequest struct {
	AssetID string `json:"assetId" binding:"required"`
	Actor   string `json:"actor"`
}

func (c *Controller) initiateShield(ctx *gin.Context) {
	var req initiateShieldRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	shield, err := c.initiateShieldForAsset(ctx, req.AssetID, actorOr(req.Actor, "shield-api"))
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	ctx.JSON(http.StatusCreated, shield)
}

type submitShieldAnswersRequest struct {
	Answers []model.AnswerSubmission `json:"answers" binding:"required"`
	Actor   string                   `json:"actor"`
}

func (c *Controller) submitShieldAnswers(ctx *gin.Context) {
	shield, ok := c.loadShield(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectShieldState(ctx, shield, model.WaitingForAnswersShieldState) {
		return
	}
	var req submitShieldAnswersRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.validateAnswerSubmissions(ctx, model.ShieldQuestionType, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	if err := c.DataSvc.SaveShieldAnswers(ctx, shield.ID, req.Answers, actorOr(req.Actor, "shield-api")); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "answers submitted"})
}

type finalizeShieldAnswersRequest struct {
	Answers []model.AnswerSubmission `json:"answers"`
	Actor   string                   `json:"actor"`
}

// finalizeShieldAnswers requires all the shield's questions to be answered before the shield
// moves on to its evidences.
func (c *Controller) finalizeShieldAnswers(ctx *gin.Context) {
	shield, ok := c.loadShield(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectShieldState(ctx, shield, model.WaitingForAnswersShieldState) {
		return
	}
	var req finalizeShieldAnswersRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.validateAnswerSubmissions(ctx, model.ShieldQuestionType, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	questions, err := c.DataSvc.RetrieveQuestionsByType(ctx, model.ShieldQuestionType)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	stored, err := c.DataSvc.RetrieveAnswersByShieldID(ctx, shield.ID)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	if err := validateAllQuestionsAnswered(questions, stored, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	actor := actorOr(req.Actor, "shield-api")
	if err := c.DataSvc.SaveShieldAnswers(ctx, shield.ID, req.Answers, actor); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	shield.State = model.WaitingForEvidencesShieldState
	shield.UpdatedBy = actor
	if err := c.DataSvc.UpdateShield(ctx, shield); err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "answers finalized"})
}

type submitShieldEvidencesRequest struct {
	Evidences []model.EvidenceSubmission `json:"evidences" binding:"required"`
	Actor     string                     `json:"actor"`
}

func (c *Controller) submitShieldEvidences(ctx *gin.Context) {
	shield, ok := c.loadShield(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectShieldState(ctx, shield, model.WaitingForEvidencesShieldState) {
		return
	}
	var req submitShieldEvidencesRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.SaveShieldEvidences(ctx, shield.ID, req.Evidences, actorOr(req.Actor, "shield-api")); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "evidences submitted"})
}

type finalizeShieldEvidencesRequest struct {
	Evidences []model.EvidenceSubmission `json:"evidences"`
	Actor     string                     `json:"actor"`
}

// finalizeShieldEvidences requires evidence for every question that asks for it, then scores
// and completes the shield.
func (c *Controller) finalizeShieldEvidences(ctx *gin.Context) {
	shield, ok := c.loadShield(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectShieldState(ctx, shield, model.WaitingForEvidencesShieldState) {
		return
	}
	var req finalizeShieldEvidencesRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	actor := actorOr(req.Actor, "shield-api")
	questions, err := c.DataSvc.RetrieveQuestionsByType(ctx, model.ShieldQuestionType)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	existing, err := c.DataSvc.RetrieveShieldEvidencesByShieldID(ctx, shield.ID)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	if err := validateRequiredEvidences(questions, mergeEvidenceSubmissions(existing, req.Evidences)); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	if err := c.DataSvc.SaveShieldEvidences(ctx, shield.ID, req.Evidences, actor); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	stored, err := c.DataSvc.RetrieveAnswersByShieldID(ctx, shield.ID)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	score := int(math.Round(answers.Score(stored)))
	if err := c.DataSvc.CompleteShield(ctx, shield.ID, score, actor); err != nil {
		writeDataError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "evidences finalized", "score": score})
}

func (c *Controller) loadShield(ctx *gin.Context, id string) (model.Shield, bool) {
	shield, err := c.DataSvc.RetrieveShieldByID(ctx, id)
	if err != nil {
		writeDataError(ctx, err)
		return model.Shield{}, false
	}
	return shield, true
}

func expectShieldState(ctx *gin.Context, shield model.Shield, want model.ShieldState) bool {
	if shield.State == want {
		return true
	}
	newError(ctx, http.StatusConflict, fmt.Errorf("shield is %s, want %s", shield.State, want))
	return false
}

func validateAllQuestionsAnswered(questions []model.Question, stored []model.UserAnswerDetail, final []model.AnswerSubmission) error {
	answered := make(map[string]bool, len(questions))
	for _, userAnswer := range stored {
		answered[userAnswer.QuestionID] = true
	}
	for _, submission := range final {
		answered[submission.QuestionID] = len(submission.AnswerIDs) > 0
	}
	missing := []string{}
	for _, question := range questions {
		if !answered[question.ID] {
			missing = append(missing, question.ID)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: unanswered questions: %s", errIncompleteShield, strings.Join(missing, ", "))
	}
	return nil
}

func validateRequiredEvidences(questions []model.Question, evidences []model.ShieldEvidence) error {
	provided := make(map[string]bool, len(evidences))
	for _, evidence := range evidences {
		provided[evidence.QuestionID] = (evidence.Desc != nil && *evidence.Desc != "") || (evidence.URL != nil && *evidence.URL != "")
	}
	missing := []string{}
	for _, question := range questions {
		if question.EvidenceRequired && !provided[question.ID] {
			missing = append(missing, question.ID)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: missing evidence for: %s", errIncompleteShield, strings.Join(missing, ", "))
	}
	return nil
}

func mergeEvidenceSubmissions(existing []model.ShieldEvidence, submissions []model.EvidenceSubmission) []model.ShieldEvidence {
	merged := make(map[string]model.ShieldEvidence, len(existing)+len(submissions))
	for _, evidence := range existing {
		merged[evidence.QuestionID] = evidence
	}
	for _, submission := range submissions {
		desc, url := submission.Description, submission.URL
		merged[submission.QuestionID] = model.ShieldEvidence{QuestionID: submission.QuestionID, Desc: &desc, URL: &url}
	}
	result := make([]model.ShieldEvidence, 0, len(merged))
	for _, evidence := range merged {
		result = append(result, evidence)
	}
	return result
}
