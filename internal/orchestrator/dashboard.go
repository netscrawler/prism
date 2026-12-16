package orchestrator

import (
	"context"
	"encoding/json"
	"errors"

	"support_bot/internal/artifact"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/pipeline"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func (o *Orchestrator) publishDashboards(
	ctx context.Context, run models.Run, result *pipeline.Result,
) (bool, error) {
	if run.Kind != models.RunKindCron && run.Kind != models.RunKindManual ||
		run.ID == uuid.Nil || run.ReportID == uuid.Nil || result == nil || result.Dashboard == nil {
		return false, nil
	}

	if o.artifacts == nil {
		return false, artifact.ErrUnavailable
	}

	version, err := dashboardVersion(run, *result.Dashboard)
	if err != nil {
		return false, err
	}

	saved := false

	for _, file := range result.Artifacts {
		if file.HTML == nil {
			continue
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			return saved, errors.Join(err, ctxErr)
		}

		version.NodeID = file.NodeID
		version.ScriptHashes = append([]string{}, file.HTML.ScriptHashes...)

		clickMap, marshalErr := json.Marshal(file.HTML.ClickMap)
		if marshalErr != nil {
			err = errors.Join(err, marshalErr)

			continue
		}

		version.ClickMap = clickMap
		if publishErr := o.artifacts.PublishDashboard(
			ctx,
			version,
			file.Bytes,
		); publishErr != nil {
			err = errors.Join(err, publishErr)

			continue
		}

		saved = true
	}

	return saved, err
}

func dashboardVersion(
	run models.Run, data pipeline.DashboardRun,
) (sqlcgen.InsertDashboardVersionParams, error) {
	version := sqlcgen.InsertDashboardVersionParams{
		ReportID: pgtype.UUID{Bytes: run.ReportID, Valid: true},
		RunID:    pgtype.UUID{Bytes: run.ID, Valid: true},
		Defaults: data.Defaults,
	}
	if data.Period != nil {
		raw, err := json.Marshal(data.Period)
		if err != nil {
			return version, err
		}

		version.Period = raw
	}

	values := data.Params
	if values == nil {
		values = params.Values{}
	}

	var err error

	version.Params, err = json.Marshal(values)

	return version, err
}
