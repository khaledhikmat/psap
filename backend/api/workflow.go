package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
)

type createAssessmentRequest struct {
	Mode    model.AssessmentMode `json:"mode" binding:"required"`
	AssetID string               `json:"assetId"`
	Actor   string               `json:"actor"`
	Asset   *struct {
		Name              string `json:"name" binding:"required"`
		Campus            string `json:"campus" binding:"required"`
		Building          string `json:"building"`
		Section           string `json:"section"`
		Level             string `json:"level"`
		Wing              string `json:"wing"`
		Floor             string `json:"floor"`
		Space             string `json:"space"`
		Priority          string `json:"priority"`
		BusinessOwnerID   string `json:"businessOwnerId" binding:"required"`
		BusinessManagerID string `json:"businessManagerId" binding:"required"`
	} `json:"asset"`
}

func (c *Controller) createAssessment(ctx *gin.Context) {
	var req createAssessmentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	assessmentID, err := newRecordID("assessment-")
	if err != nil {
		newError(ctx, http.StatusInternalServerError, err)
		return
	}
	actor := actorOr(req.Actor, "assessment-api")
	createAsset := req.Mode == model.NewAssetAssessmentMode
	assetID := req.AssetID
	var asset model.Asset
	if createAsset {
		if req.Asset == nil {
			newError(ctx, http.StatusBadRequest, fmt.Errorf("asset is required for a new assessment"))
			return
		}
		assetID, err = newRecordID("asset-")
		if err != nil {
			newError(ctx, http.StatusInternalServerError, err)
			return
		}
		asset = model.Asset{
			ID: assetID, Name: req.Asset.Name, Campus: req.Asset.Campus, Building: req.Asset.Building,
			Section: req.Asset.Section, Level: req.Asset.Level, Wing: req.Asset.Wing, Floor: req.Asset.Floor, Space: req.Asset.Space,
			Priority: req.Asset.Priority, BusinessOwnerID: &req.Asset.BusinessOwnerID, BusinessManagerID: &req.Asset.BusinessManagerID,
		}
	} else if req.Mode == model.ExistingAssetAssessmentMode {
		if assetID == "" {
			newError(ctx, http.StatusBadRequest, fmt.Errorf("assetId is required for an existing assessment"))
			return
		}
		if asset, err = c.DataSvc.RetrieveAssetByID(ctx, assetID); err != nil {
			writeDataError(ctx, err)
			return
		}
	} else {
		newError(ctx, http.StatusBadRequest, fmt.Errorf("mode must be new or existing"))
		return
	}
	assessment := model.Assessment{ID: assessmentID, AssetID: assetID, Mode: req.Mode, CreatedBy: actor, UpdatedBy: actor}
	if err := c.DataSvc.CreateAssessment(ctx, assessment, asset, createAsset); err != nil {
		writeDataError(ctx, err)
		return
	}
	created, err := c.DataSvc.RetrieveAssessmentByID(ctx, assessmentID)
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	ctx.JSON(http.StatusCreated, created)
}

type submitAggregateLaunchRequest struct {
	Answers  []model.AnswerSubmission `json:"answers" binding:"required"`
	Attested bool                     `json:"attested"`
	Actor    string                   `json:"actor"`
}

func (c *Controller) submitAssessmentLaunch(ctx *gin.Context) {
	var req submitAggregateLaunchRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.SubmitAssessmentLaunch(ctx, ctx.Param("id"), req.Answers, actorOr(req.Actor, "assessment-api"), req.Attested); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

type reviewLaunchRequest struct {
	Accepted bool   `json:"accepted"`
	Note     string `json:"note"`
	Actor    string `json:"actor"`
}

func (c *Controller) reviewAssessmentLaunch(ctx *gin.Context) {
	var req reviewLaunchRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.ReviewAssessmentLaunch(ctx, ctx.Param("id"), req.Accepted, req.Note, actorOr(req.Actor, "assessment-api")); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

type submitThreatRequest struct {
	Answers   []model.AnswerSubmission   `json:"answers" binding:"required"`
	Evidences []model.EvidenceSubmission `json:"evidences" binding:"required"`
	Actor     string                     `json:"actor"`
}

func (c *Controller) submitAssessmentThreat(ctx *gin.Context) {
	var req submitThreatRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.SubmitAssessmentThreat(ctx, ctx.Param("id"), req.Answers, req.Evidences, actorOr(req.Actor, "assessment-api")); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

type finalizeAssessmentTierRequest struct {
	TierID string `json:"tierId"`
	Note   string `json:"note"`
	Actor  string `json:"actor"`
}

func (c *Controller) finalizeAssessmentTier(ctx *gin.Context) {
	var req finalizeAssessmentTierRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.FinalizeAssessmentTier(ctx, ctx.Param("id"), req.TierID, req.Note, actorOr(req.Actor, "assessment-api")); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

type submitAssessmentShieldRequest struct {
	Answers []model.AnswerSubmission `json:"answers" binding:"required"`
	Actor   string                   `json:"actor"`
}

func (c *Controller) submitAssessmentShield(ctx *gin.Context) {
	var req submitAssessmentShieldRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.SubmitAssessmentShield(ctx, ctx.Param("id"), req.Answers, actorOr(req.Actor, "assessment-api")); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

type submitAssessmentBaselineRequest struct {
	Decisions []model.BaselineSubmission `json:"decisions" binding:"required"`
	Actor     string                     `json:"actor"`
}

func (c *Controller) submitAssessmentBaselines(ctx *gin.Context) {
	var req submitAssessmentBaselineRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		newError(ctx, http.StatusBadRequest, err)
		return
	}
	if err := c.DataSvc.SubmitAssessmentBaselines(ctx, ctx.Param("id"), req.Decisions, actorOr(req.Actor, "assessment-api")); err != nil {
		writeWorkflowError(ctx, err)
		return
	}
	c.respondAssessment(ctx, ctx.Param("id"))
}

func (c *Controller) respondAssessment(ctx *gin.Context, id string) {
	assessment, err := c.DataSvc.RetrieveAssessmentByID(ctx, id)
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, assessment)
}

type assessmentDetail struct {
	Assessment        model.Assessment           `json:"assessment"`
	Asset             model.Asset                `json:"asset"`
	Launch            *model.Launch              `json:"launch,omitempty"`
	LaunchAnswers     []model.UserAnswerDetail   `json:"launchAnswers"`
	Threat            *model.Threat              `json:"threat,omitempty"`
	ThreatAnswers     []model.UserAnswerDetail   `json:"threatAnswers"`
	ThreatEvidences   []model.ThreatEvidence     `json:"threatEvidences"`
	Shield            *model.Shield              `json:"shield,omitempty"`
	ShieldAnswers     []model.UserAnswerDetail   `json:"shieldAnswers"`
	BaselineDecisions []model.AssessmentBaseline `json:"baselineDecisions"`
	ActionItems       []model.ActionItem         `json:"actionItems"`
}

func (c *Controller) showAssessmentDetail(ctx *gin.Context) {
	assessment, err := c.DataSvc.RetrieveAssessmentByID(ctx, ctx.Param("id"))
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	asset, err := c.DataSvc.RetrieveAssetByID(ctx, assessment.AssetID)
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	detail := assessmentDetail{Assessment: assessment, Asset: asset,
		LaunchAnswers: []model.UserAnswerDetail{}, ThreatAnswers: []model.UserAnswerDetail{}, ThreatEvidences: []model.ThreatEvidence{},
		ShieldAnswers: []model.UserAnswerDetail{}, BaselineDecisions: []model.AssessmentBaseline{}, ActionItems: []model.ActionItem{},
	}
	if assessment.LaunchID != nil {
		launch, e := c.DataSvc.RetrieveLaunchByID(ctx, *assessment.LaunchID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.Launch = &launch
		answers, e := c.DataSvc.RetrieveAnswersByLaunchID(ctx, launch.ID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.LaunchAnswers = answers
	}
	if assessment.ThreatID != nil {
		threat, e := c.DataSvc.RetrieveThreatByID(ctx, *assessment.ThreatID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.Threat = &threat
		answers, e := c.DataSvc.RetrieveAnswersByThreatID(ctx, threat.ID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.ThreatAnswers = answers
		evidences, e := c.DataSvc.RetrieveThreatEvidencesByThreatID(ctx, threat.ID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.ThreatEvidences = evidences
	}
	if assessment.ShieldID != nil {
		shield, e := c.DataSvc.RetrieveShieldByID(ctx, *assessment.ShieldID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.Shield = &shield
		answers, e := c.DataSvc.RetrieveAnswersByShieldID(ctx, shield.ID)
		if e != nil {
			writeDataError(ctx, e)
			return
		}
		detail.ShieldAnswers = answers
	}
	decisions, err := c.DataSvc.RetrieveAssessmentBaselines(ctx, assessment.ID)
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	detail.BaselineDecisions = decisions
	items, err := c.DataSvc.RetrieveActionItemsByAssessmentID(ctx, assessment.ID)
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	detail.ActionItems = items
	ctx.JSON(http.StatusOK, detail)
}
