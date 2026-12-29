package service

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery"
	"prism/internal/delivery/guard"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunDeliveries запускает рассылку снимков у владельца очереди.
func (m *DashboardManager) RunDeliveries(
	ctx context.Context,
	dispatcher *delivery.Dispatcher,
) {
	runMinutes(ctx, func(ctx context.Context, tick time.Time) {
		rows, err := m.q.ListDashboardDeliveries(ctx)
		if err != nil {
			m.log.ErrorContext(ctx, "cannot load dashboard deliveries")

			return
		}

		for _, row := range rows {
			if ctx.Err() != nil {
				return
			}

			if err := m.deliverSnapshot(
				ctx,
				dispatcher,
				row,
				tick,
			); err != nil {
				m.log.ErrorContext(
					ctx,
					"dashboard delivery failed",
					"dashboard_id",
					uuid.UUID(row.DashboardID.Bytes),
					"revision",
					uuid.UUID(row.Revision.Bytes),
				)
			}
		}
	})
}

func (m *DashboardManager) deliverSnapshot(
	ctx context.Context,
	dispatcher *delivery.Dispatcher,
	row sqlcgen.ListDashboardDeliveriesRow,
	tick time.Time,
) error {
	previous := tick.Add(-time.Minute).In(m.datasets.snapshots.Location)
	schedule, err := models.ParseCron(row.Expression)

	if err != nil || !schedule.Next(previous).Equal(tick) {
		return err
	}

	if leaseErr := runqueue.CheckLease(ctx, m.q); leaseErr != nil {
		return leaseErr
	}

	n, err := m.q.ClaimDashboardDelivery(
		ctx,
		sqlcgen.ClaimDashboardDeliveryParams{
			Revision: row.Revision,
			Tick:     pgtype.Timestamptz{Time: tick, Valid: true},
		},
	)
	if err != nil || n == 0 {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, m.datasets.timeout)
	defer cancel()

	author, _, err := auth.ReadRunAuthor(ctx, m.q, row.AccountID)
	if err != nil {
		return err
	}

	ctx = auth.WithPrincipal(ctx, author)

	input, err := decodeDashboardDelivery(
		row.CronID.Bytes,
		row.RecipientID.Bytes,
		row.Snapshot,
	)
	if err != nil {
		return err
	}

	if !input.Snapshot.snapshot() {
		return invalidExport()
	}

	recipient, err := dashboardDeliveryRecipient(ctx, m.q, *input)
	if err != nil {
		return err
	}

	current, err := m.q.CurrentDashboardVersion(ctx, row.DashboardID)
	if err != nil {
		return err
	}

	input.Snapshot.Version = current.Version

	result, err := m.prepareExport(
		ctx,
		row.DashboardID.Bytes,
		input.Snapshot,
		nil,
	)
	if err != nil {
		return err
	}

	ctx = m.guardDashboardSend(
		ctx,
		row.AccountID,
		*input,
		recipient,
		result,
		func(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
			return q.CheckDashboardDelivery(
				ctx,
				sqlcgen.CheckDashboardDeliveryParams{
					Revision:   row.Revision,
					Expression: row.Expression,
				},
			)
		},
	)

	name := fmt.Sprintf(
		"dashboard-%s-%s.%s",
		uuid.UUID(row.Revision.Bytes),
		tick.UTC().Format("20060102-1504"),
		input.Snapshot.Format,
	)
	file := models.NewArtifactData(
		layout.Format(input.Snapshot.Format),
		name,
		result.file,
	)
	// В отличие от HTML отчёта, автономный снимок всегда доставляется файлом.
	_, _, sendErr := dispatcher.Send(ctx, &models.Message{
		ReportName: current.Name,
		Files:      []models.Data{file},
		Recipients: []models.Recipient{recipient},
	})

	return sendErr
}

func (m *DashboardManager) guardDashboardSend(
	ctx context.Context,
	owner pgtype.UUID,
	input DashboardDelivery,
	recipient models.Recipient,
	result *DashboardResult,
	activeRule func(context.Context, *sqlcgen.Queries) (bool, error),
) context.Context {
	return guard.WithCheck(ctx, func(ctx context.Context) error {
		if err := runqueue.CheckLease(ctx, m.q); err != nil {
			return err
		}

		return m.datasets.datasetTx(ctx, func(q *sqlcgen.Queries) error {
			if _, _, err := auth.ReadRunAuthor(
				ctx,
				q,
				owner,
			); err != nil {
				return err
			}

			active, err := activeRule(ctx, q)
			if err != nil {
				return err
			}

			if !active {
				return auth.ErrPermissionDenied
			}

			target, err := dashboardDeliveryRecipient(ctx, q, input)
			if err != nil {
				return err
			}

			if !reflect.DeepEqual(recipient, target) {
				return auth.ErrPermissionDenied
			}

			return result.recheck(q)
		})
	})
}
