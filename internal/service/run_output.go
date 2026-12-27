package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"prism/internal/artifact"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
)

// Двоеточие запрещено в ID узла, поэтому ключ не пересекается с live.
const (
	outputViewPrefix = "view:"
)

// EnqueueOutputView ищет готовое представление и только при праве использования запускает view.
func (a *RunAdmission) EnqueueOutputView(
	ctx context.Context,
	request runqueue.RunRequest,
	nodeID string,
	files *artifact.Store,
) (DashboardLiveAdmission, error) {
	var result DashboardLiveAdmission

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		access, err := lockVisibleReport(ctx, q, request.ReportID)
		if err != nil {
			return err
		}

		if request.ReportRevision != access.report.Revision {
			return ErrViewRevisionChanged
		}

		definition, err := dsl.Parse(access.report.Dsl)
		if err != nil {
			return fmt.Errorf("read output report DSL: %w", err)
		}

		if !dashboardNodeID.MatchString(nodeID) ||
			!slices.ContainsFunc(definition.Nodes, func(node dsl.Node) bool {
				return node.ID == nodeID &&
					len(dsl.ReportFormats([]dsl.Node{node})) > 0
			}) {
			return models.ErrNotFound
		}

		result, err = a.acceptOutputView(
			ctx,
			q,
			access,
			definition,
			files,
			store.RunSnapshotOptions{
				Channel:  runChannelWeb,
				Base:     time.Now(),
				Period:   request.Period,
				Params:   request.Params,
				ViewNode: nodeID,
			},
		)

		return err
	})

	return result, err
}

func (a *RunAdmission) acceptOutputView(
	ctx context.Context,
	q *sqlcgen.Queries,
	access runAccess,
	definition dsl.Report,
	files *artifact.Store,
	options store.RunSnapshotOptions,
) (DashboardLiveAdmission, error) {
	report := access.report
	result := DashboardLiveAdmission{
		OutputView: true,
		Revision:   report.Revision,
	}

	run, filter, err := a.viewInputs(
		access,
		definition,
		outputViewPrefix+options.ViewNode,
		options,
	)
	if err != nil {
		return result, err
	}

	inactive := !report.Active || report.Archived
	readOnly := inactive || access.mask&2 == 0

	var current runqueue.ViewAdmission

	if !readOnly {
		filter.Files = files

		current, _, err = a.queue.LookupView(ctx, q, run, filter)
		if err != nil {
			return result, err
		}

		if current.ResultID != uuid.Nil && !current.Refreshing {
			result.ViewAdmission, result.Cached = current, true

			return result, nil
		}
	}

	args := sqlcgen.FindOutputResultsParams{
		ReportID:   report.ID,
		AccountID:  run.AuthorID,
		NodeID:     options.ViewNode,
		Revision:   report.Revision,
		ViewTarget: filter.NodeID,
		Inactive:   inactive,
		ReadOnly:   readOnly,
	}

	saved, err := findOutputResults(ctx, q, args, filter)
	if err != nil {
		return result, err
	}

	for _, row := range saved {
		if !outputAvailable(files, row) {
			continue
		}

		result.Cached, result.GeneratedAt, result.Revision = true, row.CreatedAt.Time, row.Revision
		if row.History {
			result.FallbackRunID = uuid.UUID(row.ID.Bytes)
		} else {
			result.ResultID = uuid.UUID(row.ID.Bytes)
			result.NoData = row.NoData
		}

		return result, nil
	}

	if readOnly {
		result.Unavailable = true

		return result, nil
	}

	result.ViewAdmission = current
	if !current.Refreshing {
		result.ViewAdmission, err = a.enqueueView(
			ctx,
			q,
			report,
			run,
			filter,
			options,
		)
		if err != nil {
			return result, err
		}
	}

	if result.Refreshing {
		result.WaitID = a.viewWaitID(
			access.account.AccountID,
			uuid.UUID(report.ID.Bytes),
			result.PendingRun,
		)
		result.ResultID, result.NoData = uuid.Nil, false
	} else {
		result.Cached = true
	}

	return result, nil
}

func findOutputResults(
	ctx context.Context,
	q *sqlcgen.Queries,
	args sqlcgen.FindOutputResultsParams,
	filter runqueue.ViewFilter,
) ([]sqlcgen.FindOutputResultsRow, error) {
	var err error

	if filter.Period != nil {
		args.Period, err = json.Marshal(filter.Period)
		if err != nil {
			return nil, err
		}
	}

	args.Params, err = json.Marshal(filter.Params)
	if err != nil {
		return nil, err
	}

	return q.FindOutputResults(ctx, args)
}

func outputAvailable(
	files *artifact.Store,
	row sqlcgen.FindOutputResultsRow,
) bool {
	if row.NoData {
		return true
	}

	if files == nil {
		return false
	}

	var (
		file *os.File
		err  error
	)

	if row.History {
		file, err = files.OpenDashboard(row.HtmlPath, row.SizeBytes)
	} else {
		file, err = files.Open(sqlcgen.Artifact{
			RunID:     row.RunID,
			ID:        row.ArtifactID,
			SizeBytes: row.SizeBytes,
			ExpiresAt: row.ExpiresAt,
		}, time.Now())
	}

	return err == nil && file.Close() == nil
}
