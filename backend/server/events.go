package server

import (
	"context"
	"log/slog"

	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service"
	"github.com/khaledhikmat/psap/service/lgr"
)

// procEvent handles an event reported by the API layer. The data service no longer stores
// events, so they are logged.
func procEvent(_ context.Context, _ service.ServicesFactory, evt interface{}) {
	if e, ok := evt.(model.CustomEvent); ok {
		lgr.Logger.Error(
			e.Message,
			slog.String("source", e.Source),
			slog.String("sourceType", e.SourceType),
			slog.String("severity", e.Severity),
			slog.String("error", e.Inner),
		)
		return
	}
	lgr.Logger.Info("event", slog.Any("event", evt))
}
