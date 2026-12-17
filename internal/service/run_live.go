package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/export/layout"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrLiveDisabled означает, что отчёт показывает сохранённые версии.
var ErrLiveDisabled = errors.New("live dashboard is disabled")

// DashboardLiveAdmission описывает состояние живого запроса и ссылку на резервную версию.
type DashboardLiveAdmission struct {
	runqueue.ViewAdmission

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
		account, err := auth.MutationPrincipal(ctx, q)
		if err != nil {
			return err
		}

		if !auth.HasPerm(account, auth.PermReportsRead) {
			return auth.ErrPermissionDenied
		}

		accountID := pgtype.UUID{Bytes: account.AccountID, Valid: true}
		visible, err := q.LockVisibleReportForRun(
			ctx,
			sqlcgen.LockVisibleReportForRunParams{
				ReportID:   pgtype.UUID{Bytes: request.ReportID, Valid: true},
				Privileged: auth.IsEditorOrAdmin(account),
				AccountID:  accountID,
			},
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("read live report: %w", err)
		}

		report := visible.Report
		if report.Archived || !report.Active {
			return models.ErrNotFound
		}

		result, err = a.acceptLive(ctx, q, report, account, request, nodeID)

		return err
	})

	return result, err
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
	period, resolved, fields := a.snapshots.ResolveFilters(definition, options)

	if len(fields) != 0 {
		return result, &store.RunValidationError{Fields: fields}
	}

	filter := runqueue.ViewFilter{
		NodeID: nodeID,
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
	if err != nil {
		return result, err
	}

	if !found {
		if !a.ready() {
			return result, runqueue.ErrExecutorUnavailable
		}

		run.Snapshot, err = a.snapshots.Build(ctx, q, report, options)
		if err != nil {
			return result, err
		}

		reply, err = a.queue.EnqueueView(ctx, q, run, filter)
		if err != nil {
			return result, err
		}
	}

	result.ViewAdmission = reply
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
