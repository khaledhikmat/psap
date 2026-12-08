package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/data"
)

var (
	errIncompleteShield = errors.New("shield is incomplete")
)

func newRecordID(prefix string) (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate record ID: %w", err)
	}
	return prefix + hex.EncodeToString(bytes[:]), nil
}

func writeDataError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, data.ErrNotFound):
		newError(ctx, http.StatusNotFound, err)
	case errors.Is(err, data.ErrAlreadyExists):
		newError(ctx, http.StatusConflict, err)
	case errors.Is(err, data.ErrInvalidState):
		newError(ctx, http.StatusConflict, err)
	default:
		newError(ctx, http.StatusInternalServerError, err)
	}
}

func writeWorkflowError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, data.ErrInvalid):
		newError(ctx, http.StatusBadRequest, err)
	case errors.Is(err, data.ErrInvalidState):
		newError(ctx, http.StatusConflict, err)
	case errors.Is(err, data.ErrNotFound):
		newError(ctx, http.StatusNotFound, err)
	case errors.Is(err, data.ErrAlreadyExists):
		newError(ctx, http.StatusConflict, err)
	default:
		newError(ctx, http.StatusInternalServerError, err)
	}
}

func writeSubmissionError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, data.ErrInvalid), errors.Is(err, errIncompleteShield):
		newError(ctx, http.StatusBadRequest, err)
	case errors.Is(err, data.ErrInvalidState):
		newError(ctx, http.StatusConflict, err)
	default:
		newError(ctx, http.StatusInternalServerError, err)
	}
}

// actorOr returns the worker who performs a request, or fallback when the request names none.
// The demo has no authentication: the client reports who is acting.
func actorOr(actor, fallback string) string {
	if actor == "" {
		return fallback
	}
	return actor
}

// initiateShieldForAsset starts a shield for the asset, replacing any shield still in progress.
// It joins the asset's latest validated launch assessment, or starts a new one.
func (c *Controller) initiateShieldForAsset(ctx *gin.Context, assetID, actor string) (model.Shield, error) {
	assessmentID := ""
	launches, err := c.DataSvc.RetrieveLaunchesByAssetID(ctx, assetID)
	if err != nil {
		return model.Shield{}, err
	}
	for _, launch := range launches {
		if launch.State == model.TierValidatedLaunchState {
			assessmentID = launch.AssetmentID
		}
	}
	if assessmentID == "" {
		if assessmentID, err = newRecordID("assessment-"); err != nil {
			return model.Shield{}, err
		}
	}

	shieldID, err := newRecordID("shield-")
	if err != nil {
		return model.Shield{}, err
	}
	shield := model.Shield{
		ID:          shieldID,
		AssetID:     assetID,
		AssetmentID: assessmentID,
		State:       model.WaitingForAnswersShieldState,
		CreatedBy:   actor,
		UpdatedBy:   actor,
	}
	if err := c.DataSvc.InitiateShield(ctx, shield); err != nil {
		return model.Shield{}, err
	}
	return c.DataSvc.RetrieveShieldByID(ctx, shieldID)
}
