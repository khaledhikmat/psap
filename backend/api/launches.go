package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/data"
	"github.com/khaledhikmat/psap/utils/answers"
)

func (c *Controller) listLaunches(ctx *gin.Context) {
	var (
		result []model.Launch
		err    error
	)
	if assetID := ctx.Query("assetId"); assetID != "" {
		result, err = c.DataSvc.RetrieveLaunchesByAssetID(ctx, assetID)
	} else {
		result, err = c.DataSvc.RetrieveLaunches(ctx)
	}
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

func (c *Controller) showLaunch(ctx *gin.Context) {
	launch, ok := c.loadLaunch(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	ctx.JSON(http.StatusOK, launch)
}

func (c *Controller) listLaunchAnswers(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveAnswersByLaunchID(ctx, ctx.Param("id"))
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

type initiateLaunchRequest struct {
	AssetID string `json:"assetId" binding:"required"`
	Actor   string `json:"actor"`
}

func (c *Controller) initiateLaunch(ctx *gin.Context) {
	var req initiateLaunchRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}

	launchID, err := newRecordID("launch-")
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	assessmentID, err := newRecordID("assessment-")
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	actor := actorOr(req.Actor, "launch-api")
	launch := model.Launch{
		ID:          launchID,
		AssetID:     req.AssetID,
		AssetmentID: assessmentID,
		State:       model.WaitingForAnswersLaunchState,
		CreatedBy:   actor,
		UpdatedBy:   actor,
	}
	if err := c.DataSvc.InitiateLaunch(ctx, launch); err != nil {
		writeDataError(ctx, err)
		return
	}
	created, ok := c.loadLaunch(ctx, launchID)
	if !ok {
		return
	}
	ctx.JSON(http.StatusCreated, created)
}

type submitLaunchAnswersRequest struct {
	Answers []model.AnswerSubmission `json:"answers" binding:"required"`
	Actor   string                   `json:"actor"`
}

func (c *Controller) submitLaunchAnswers(ctx *gin.Context) {
	launch, ok := c.loadLaunch(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectLaunchState(ctx, launch, model.WaitingForAnswersLaunchState) {
		return
	}
	var req submitLaunchAnswersRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.validateAnswerSubmissions(ctx, model.LaunchQuestionType, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	if err := c.DataSvc.SaveLaunchAnswers(ctx, launch.ID, req.Answers, actorOr(req.Actor, "launch-api")); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "answers submitted"})
}

type finalizeLaunchAnswersRequest struct {
	Answers []model.AnswerSubmission `json:"answers"`
	Actor   string                   `json:"actor"`
}

// finalizeLaunchAnswers saves the last answers, calculates the tier and hands the launch to
// the business manager. Questions left unanswered earn no points.
func (c *Controller) finalizeLaunchAnswers(ctx *gin.Context) {
	launch, ok := c.loadLaunch(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectLaunchState(ctx, launch, model.WaitingForAnswersLaunchState) {
		return
	}
	var req finalizeLaunchAnswersRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	actor := actorOr(req.Actor, "launch-api")
	if err := c.validateAnswerSubmissions(ctx, model.LaunchQuestionType, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	if err := c.DataSvc.SaveLaunchAnswers(ctx, launch.ID, req.Answers, actor); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	tierID, err := c.calculateTier(ctx, launch.ID)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	launch.TierID = &tierID
	launch.State = model.WaitingForTierApprovalLaunchState
	launch.Reminders, launch.Warnings, launch.Escalations = 0, 0, 0
	launch.UpdatedBy = actor
	if err := c.DataSvc.UpdateLaunch(ctx, launch); err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "answers finalized", "tierId": tierID})
}

type reviseLaunchAnswersRequest struct {
	Answers []model.AnswerSubmission `json:"answers" binding:"required"`
	Actor   string                   `json:"actor"`
}

// reviseLaunchAnswers lets the reviewer correct the owner's answers while the launch waits
// for tier approval. The tier is recalculated from the revised answers.
func (c *Controller) reviseLaunchAnswers(ctx *gin.Context) {
	launch, ok := c.loadLaunch(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectLaunchState(ctx, launch, model.WaitingForTierApprovalLaunchState) {
		return
	}
	var req reviseLaunchAnswersRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.validateAnswerSubmissions(ctx, model.LaunchQuestionType, req.Answers); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	actor := actorOr(req.Actor, "launch-api")
	if err := c.DataSvc.SaveLaunchAnswers(ctx, launch.ID, req.Answers, actor); err != nil {
		writeSubmissionError(ctx, err)
		return
	}
	tierID, err := c.calculateTier(ctx, launch.ID)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	launch.TierID = &tierID
	launch.UpdatedBy = actor
	if err := c.DataSvc.UpdateLaunch(ctx, launch); err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "answers revised", "tierId": tierID})
}

type validateLaunchTierRequest struct {
	TierID string `json:"tierId"`
	Actor  string `json:"actor"`
}

// validateLaunchTier confirms the calculated tier (or the tier the assessor chose instead) and
// starts the asset's SHIELD.
func (c *Controller) validateLaunchTier(ctx *gin.Context) {
	launch, ok := c.loadLaunch(ctx, ctx.Param("id"))
	if !ok {
		return
	}
	if !expectLaunchState(ctx, launch, model.WaitingForTierApprovalLaunchState) {
		return
	}
	var req validateLaunchTierRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	actor := actorOr(req.Actor, "launch-api")
	if req.TierID != "" {
		if _, err := c.DataSvc.RetrieveTierByID(ctx, req.TierID); err != nil {
			if errors.Is(err, data.ErrNotFound) {
				newError(ctx, http.StatusBadRequest, fmt.Errorf("unknown tier %q", req.TierID))
				return
			}
			newError(ctx, http.StatusInternalServerError, err)
			return
		}
	}
	if err := c.DataSvc.ValidateLaunchTier(ctx, launch.ID, req.TierID, actor); err != nil {
		writeDataError(ctx, err)
		return
	}
	shield, err := c.initiateShieldForAsset(ctx, launch.AssetID, actor)
	if err != nil {
		newError(ctx, http.StatusInternalServerError, fmt.Errorf("tier validated but shield initiation failed: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "tier validated", "shieldId": shield.ID})
}

func (c *Controller) loadLaunch(ctx *gin.Context, id string) (model.Launch, bool) {
	launch, err := c.DataSvc.RetrieveLaunchByID(ctx, id)
	if err != nil {
		writeDataError(ctx, err)
		return model.Launch{}, false
	}
	return launch, true
}

func expectLaunchState(ctx *gin.Context, launch model.Launch, want model.LaunchState) bool {
	if launch.State == want {
		return true
	}
	newError(ctx, http.StatusConflict, fmt.Errorf("launch is %s, want %s", launch.State, want))
	return false
}

func (c *Controller) validateAnswerSubmissions(ctx *gin.Context, questionType model.QuestionType, submissions []model.AnswerSubmission) error {
	questions, err := c.DataSvc.RetrieveQuestionsByType(ctx, questionType)
	if err != nil {
		return err
	}
	return answers.Validate(questions, submissions)
}

// calculateTier maps the launch's saved answers to the tier whose points range holds the score.
func (c *Controller) calculateTier(ctx *gin.Context, launchID string) (string, error) {
	saved, err := c.DataSvc.RetrieveAnswersByLaunchID(ctx, launchID)
	if err != nil {
		return "", err
	}
	tier, err := c.DataSvc.RetrieveTierByPoints(ctx, answers.Points(answers.Score(saved)))
	if err != nil {
		return "", fmt.Errorf("no tier covers the calculated points: %w", err)
	}
	return tier.ID, nil
}
