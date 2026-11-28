package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
)

// The reference data (workers, tiers, baselines, assets) is seeded into the database and only
// readable here. Assessments are created by the launch and shield endpoints.

func respond[T any](ctx *gin.Context, result T, err error) {
	if err != nil {
		writeDataError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, result)
}

func (c *Controller) listWorkers(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveWorkers(ctx)
	respond(ctx, result, err)
}

func (c *Controller) showWorker(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveWorkerByID(ctx, ctx.Param("id"))
	respond(ctx, result, err)
}

func (c *Controller) listTiers(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveTiers(ctx)
	respond(ctx, result, err)
}

func (c *Controller) showTier(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveTierByID(ctx, ctx.Param("id"))
	respond(ctx, result, err)
}

func (c *Controller) listBaselines(ctx *gin.Context) {
	var (
		result []model.Baseline
		err    error
	)
	if tierID := ctx.Query("tierId"); tierID != "" {
		result, err = c.DataSvc.RetrieveBaselinesByTierID(ctx, tierID)
	} else {
		result, err = c.DataSvc.RetrieveBaselines(ctx)
	}
	respond(ctx, result, err)
}

func (c *Controller) showBaseline(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveBaselineByID(ctx, ctx.Param("id"))
	respond(ctx, result, err)
}

func (c *Controller) listAssets(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveAssets(ctx)
	respond(ctx, result, err)
}

func (c *Controller) showAsset(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveAssetByID(ctx, ctx.Param("id"))
	respond(ctx, result, err)
}

func (c *Controller) listAssessments(ctx *gin.Context) {
	var (
		result []model.Assessment
		err    error
	)
	if assetID := ctx.Query("assetId"); assetID != "" {
		result, err = c.DataSvc.RetrieveAssessmentsByAssetID(ctx, assetID)
	} else {
		result, err = c.DataSvc.RetrieveAssessments(ctx)
	}
	respond(ctx, result, err)
}

func (c *Controller) showAssessment(ctx *gin.Context) {
	result, err := c.DataSvc.RetrieveAssessmentByID(ctx, ctx.Param("id"))
	respond(ctx, result, err)
}
