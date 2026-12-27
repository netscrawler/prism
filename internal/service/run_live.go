package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"prism/internal/artifact"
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

	Revision      int64
	Cached        bool
	OutputView    bool
	Unavailable   bool
	WaitID        string
	FallbackRunID uuid.UUID
}

// EnqueueLive проверяет доступ, возвращает имеющийся результат или принимает view.
func (a *RunAdmission) EnqueueLive(
	ctx context.Context,
	request runqueue.RunRequest,
	nodeID string, files *artifact.Store,
) (DashboardLiveAdmission, error) {
	var result DashboardLiveAdmission

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		access, err := visibleReportForView(ctx, q, request.ReportID)
		if err != nil {
			return err
		}

		result, err = a.acceptLive(ctx, q, access, request, nodeID, files)

		return err
	})

	return result, err
}

func visibleReportForView(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID uuid.UUID,
) (runAccess, error) {
	access, err := lockRunAccountAndReport(ctx, q, reportID)
	if err != nil {
		return runAccess{}, err
	}

	if access.report.Archived || !access.report.Active {
		return runAccess{}, models.ErrNotFound
	}

	return access, nil
}

func (a *RunAdmission) acceptLive(
	ctx context.Context, q *sqlcgen.Queries,
	access runAccess, request runqueue.RunRequest,
	nodeID string, files *artifact.Store,
) (DashboardLiveAdmission, error) {
	var result DashboardLiveAdmission

	report, author := access.report, access.account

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
		access,
		definition,
		nodeID,
		options, files,
	)
	if err != nil {
		return result, err
	}

	result.ViewAdmission = reply
	result.Revision = report.Revision
	result.Cached = !reply.Refreshing

	if reply.Refreshing {
		result.WaitID = a.viewWaitID(
			author.AccountID,
			request.ReportID,
			reply.PendingRun,
		)
	}

	if reply.Refreshing && reply.ResultID == uuid.Nil {
		id, err := q.LatestDashboardRun(ctx, sqlcgen.LatestDashboardRunParams{
			ReportID:  report.ID,
			NodeID:    nodeID,
			AccountID: pgtype.UUID{Bytes: author.AccountID, Valid: true},
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return result, fmt.Errorf("find fallback dashboard: %w", err)
		}

		result.FallbackRunID = uuid.UUID(id.Bytes)
	}

	return result, nil
}

func (a *RunAdmission) admitView(
	ctx context.Context, q *sqlcgen.Queries, access runAccess,
	definition dsl.Report, cacheTarget string,
	options store.RunSnapshotOptions, files *artifact.Store,
) (runqueue.ViewAdmission, error) {
	run, filter, err := a.viewInputs(access, definition, cacheTarget, options)
	if err != nil {
		return runqueue.ViewAdmission{}, err
	}

	filter.Files = files

	reply, found, err := a.queue.LookupView(ctx, q, run, filter)

	if err != nil || found {
		return reply, err
	}

	return a.enqueueView(ctx, q, access.report, run, filter, options)
}

func (a *RunAdmission) viewInputs(
	access runAccess,
	definition dsl.Report,
	cacheTarget string,
	options store.RunSnapshotOptions,
) (sqlcgen.Run, runqueue.ViewFilter, error) {
	report, author := access.report, access.account
	period, resolved, fields := a.snapshots.ResolveFilters(definition, options)

	if len(fields) != 0 {
		return sqlcgen.Run{}, runqueue.ViewFilter{}, &store.RunValidationError{
			Fields: fields,
		}
	}

	filter := runqueue.ViewFilter{
		NodeID: cacheTarget,
		TTL:    time.Duration(definition.Live.CacheTTLMinutes) * time.Minute,
		Period: period,
		Params: resolved.Values,
	}
	if access.mask&1 == 0 {
		filter.PrivateAuthor = author.AccountID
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

	return run, filter, nil
}

func (a *RunAdmission) enqueueView(
	ctx context.Context,
	q *sqlcgen.Queries,
	report sqlcgen.Report,
	run sqlcgen.Run,
	filter runqueue.ViewFilter,
	options store.RunSnapshotOptions,
) (runqueue.ViewAdmission, error) {
	if !a.ready() {
		return runqueue.ViewAdmission{}, runqueue.ErrExecutorUnavailable
	}

	snapshot, err := a.snapshots.Build(ctx, q, report, options)
	if err != nil {
		return runqueue.ViewAdmission{}, err
	}

	run.Snapshot = snapshot

	return a.queue.EnqueueView(ctx, q, run, filter)
}
