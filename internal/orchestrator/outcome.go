package orchestrator

import (
	"errors"

	"support_bot/internal/delivery/intent"
	"support_bot/internal/delivery/outcome"
	"support_bot/internal/models"
)

type runEffects struct {
	publishedArtifacts int
	outputErr          error
	deliveryConfirmed  bool
	deliveryErr        error
	dashboardSaved     bool // E5.1 sets this after committing a dashboard version.
}

func (e runEffects) status(
	kind models.RunKind,
	fileOnly bool,
) models.RunStatus {
	if errors.Is(e.deliveryErr, intent.ErrJournal) ||
		outcome.Of(e.deliveryErr) == outcome.Unknown {
		return models.RunStatusInterrupted
	}

	useful := e.deliveryConfirmed ||
		e.dashboardSaved &&
			(kind == models.RunKindManual || kind == models.RunKindCron)
	if fileOnly {
		useful = e.publishedArtifacts > 0
	}

	switch {
	case !useful:
		return models.RunStatusFailed
	case e.outputErr != nil || e.deliveryErr != nil:
		return models.RunStatusPartial
	default:
		return models.RunStatusSuccess
	}
}
