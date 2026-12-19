package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrLiveDisabled означает, что отчёт показывает сохранённые версии.
var ErrLiveDisabled = errors.New("live dashboard is disabled")

// DashboardLiveAdmission описывает состояние живого запроса и ссылку на резервную версию.
type DashboardLiveAdmission struct {
	runqueue.ViewAdmission

	WaitID        string
	FallbackRunID uuid.UUID
}

// EnqueueLive проверяет доступ, возвращает имеющийся результат или принимает view.
func (a *RunAdmission) EnqueueLive(
	ctx context.Context,
	request runqueue.RunRequest,
	nodeID string,
) (DashboardLiveAdmission, error) {
	var result DashboardLiveAdmission

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		report, account, err := visibleReportForView(ctx, q, request.ReportID)
		if err != nil {
			return err
		}

		result, err = a.acceptLive(ctx, q, report, account, request, nodeID)

		return err
	})

	return result, err
}

func visibleReportForView(
	ctx context.Context, q *sqlcgen.Queries, reportID uuid.UUID,
) (sqlcgen.Report, auth.Principal, error) {
	account, err := auth.MutationPrincipal(ctx, q)
	if err != nil {
		return sqlcgen.Report{}, account, err
	}

	if !auth.HasPerm(account, auth.PermReportsRead) {
		return sqlcgen.Report{}, account, auth.ErrPermissionDenied
	}

	visible, err := q.LockVisibleReportForRun(
		ctx,
		sqlcgen.LockVisibleReportForRunParams{
			ReportID:   pgtype.UUID{Bytes: reportID, Valid: true},
			Privileged: auth.IsEditorOrAdmin(account),
			AccountID:  pgtype.UUID{Bytes: account.AccountID, Valid: true},
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.Report{}, account, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.Report{}, account, fmt.Errorf(
			"read live report: %w",
			err,
		)
	}

	if visible.Report.Archived || !visible.Report.Active {
		return sqlcgen.Report{}, account, models.ErrNotFound
	}

	return visible.Report, account, nil
}

func (a *RunAdmission) acceptLive(
	ctx context.Context, q *sqlcgen.Queries,
	report sqlcgen.Report, author auth.Principal, request runqueue.RunRequest,
	nodeID string,
) (DashboardLiveAdmission, error) {
	var result DashboardLiveAdmission

	definition, err := dsl.Parse(report.Dsl)
	if err != nil {
		return result, fmt.Errorf("read live report DSL: %w", err)
	}

	if !definition.Live.Enabled {
		return result, ErrLiveDisabled
	}

	if !dashboardNodeID.MatchString(nodeID) ||
		!slices.ContainsFunc(definition.Nodes, func(node dsl.Node) bool {
			return node.ID == nodeID &&
				slices.Contains(
					dsl.ReportFormats([]dsl.Node{node}),
					layout.FormatHTML,
				)
		}) {
		return result, models.ErrNotFound
	}

	options := store.RunSnapshotOptions{
		Channel:  runChannelWeb,
		Base:     time.Now(),
		Period:   request.Period,
		Params:   request.Params,
		ViewNode: nodeID,
	}

	reply, err := a.admitView(
		ctx,
		q,
		report,
		author,
		definition,
		nodeID,
		options,
	)
	if err != nil {
		return result, err
	}

	result.ViewAdmission = reply
	if reply.Refreshing {
		result.WaitID = a.viewWaitID(
			author.AccountID,
			request.ReportID,
			reply.PendingRun,
		)
	}

	if reply.Refreshing && reply.ResultID == uuid.Nil {
		id, err := q.LatestDashboardRun(ctx, sqlcgen.LatestDashboardRunParams{
			ReportID: report.ID, NodeID: nodeID,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return result, fmt.Errorf("find fallback dashboard: %w", err)
		}

		result.FallbackRunID = uuid.UUID(id.Bytes)
	}

	return result, nil
}

func (a *RunAdmission) admitView(
	ctx context.Context, q *sqlcgen.Queries, report sqlcgen.Report,
	author auth.Principal, definition dsl.Report, cacheTarget string,
	options store.RunSnapshotOptions,
) (runqueue.ViewAdmission, error) {
	period, resolved, fields := a.snapshots.ResolveFilters(definition, options)

	if len(fields) != 0 {
		return runqueue.ViewAdmission{}, &store.RunValidationError{
			Fields: fields,
		}
	}

	filter := runqueue.ViewFilter{
		NodeID: cacheTarget,
		TTL:    time.Duration(definition.Live.CacheTTLMinutes) * time.Minute,
		Period: period,
		Params: resolved.Values,
	}
	run := sqlcgen.Run{
		ReportID:       report.ID,
		ReportName:     &report.Name,
		ReportRevision: &report.Revision,
		AuthorID: pgtype.UUID{
			Bytes: author.AccountID,
			Valid: true,
		},
		AuthorLogin: &author.Login,
	}

	reply, found, err := a.queue.LookupView(ctx, q, run, filter)
	if err != nil || found {
		return reply, err
	}

	if !a.ready() {
		return reply, runqueue.ErrExecutorUnavailable
	}

	run.Snapshot, err = a.snapshots.Build(ctx, q, report, options)
	if err != nil {
		return reply, err
	}

	return a.queue.EnqueueView(ctx, q, run, filter)
}
