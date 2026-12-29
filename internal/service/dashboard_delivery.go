package service

import (
	"context"
	"encoding/json"
	"errors"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DashboardDelivery хранит личный выбор снимка и ссылки на ресурсы доставки.
type DashboardDelivery struct {
	CronID      uuid.UUID              `json:"cron_id"`
	RecipientID uuid.UUID              `json:"recipient_id"`
	Snapshot    DashboardExportRequest `json:"snapshot"`
}

// GetDelivery возвращает собственную настройку, в том числе для замены недоступного получателя.
func (m *DashboardManager) GetDelivery(
	ctx context.Context,
	id uuid.UUID,
) (*DashboardDelivery, error) {
	dashboard, err := readDashboard(ctx, m.q, id, false)
	if err != nil {
		return nil, err
	}

	if !canExportDashboard(dashboard.Level) {
		return nil, m.AuditDenied(ctx, "dashboard.delivery.read")
	}

	row, err := m.q.GetDashboardDelivery(
		ctx,
		sqlcgen.GetDashboardDeliveryParams{
			DashboardID: accessUUID(id),
			AccountID:   accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Отсутствие настройки представлено в API как null.
	}

	if err != nil {
		return nil, err
	}

	return decodeDashboardDelivery(
		row.CronID.Bytes,
		row.RecipientID.Bytes,
		row.Snapshot,
	)
}

func decodeDashboardDelivery(
	cron, recipient uuid.UUID,
	snapshot []byte,
) (*DashboardDelivery, error) {
	input := &DashboardDelivery{CronID: cron, RecipientID: recipient}
	if err := json.Unmarshal(snapshot, &input.Snapshot); err != nil {
		return nil, err
	}

	return input, nil
}

// SetDelivery проверяет выбор на текущей публикации и заменяет личное расписание.
func (m *DashboardManager) SetDelivery(
	ctx context.Context,
	id uuid.UUID,
	input DashboardDelivery,
) error {
	const action = "dashboard.delivery.set"

	if !input.Snapshot.snapshot() {
		return invalidExport()
	}

	var result *DashboardResult

	_, err := dashboardDeliveryRecipient(ctx, m.q, input)
	if err == nil {
		result, err = m.prepareExport(ctx, id, input.Snapshot, nil)
	}

	if errors.Is(err, auth.ErrPermissionDenied) {
		return m.AuditDenied(ctx, action)
	}

	if _, conflict := errors.AsType[*models.VersionConflictError](
		err,
	); conflict ||
		errors.Is(err, ErrViewRevisionChanged) {
		return audit.WriteStandalone(ctx, m.pool, m.log, audit.Event{
			ObjectType: dashboardObject,
			ObjectKey:  id.String(),
			Action:     action,
			Result:     audit.ResultConflict,
		}, err)
	}

	if err != nil {
		return err
	}

	snapshot, err := json.Marshal(input.Snapshot)
	if err != nil {
		return err
	}

	return m.write(ctx, id, action, func(q *sqlcgen.Queries) error {
		if _, err := q.LockDashboard(ctx, accessUUID(id)); err != nil {
			return err
		}

		if _, err := dashboardDeliveryRecipient(ctx, q, input); err != nil {
			return err
		}

		if err := result.recheck(q); err != nil {
			return err
		}

		return q.SetDashboardDelivery(ctx, sqlcgen.SetDashboardDeliveryParams{
			DashboardID: accessUUID(id),
			AccountID:   accessActor(ctx),
			Revision:    accessUUID(uuid.New()),
			CronID:      accessUUID(input.CronID),
			RecipientID: accessUUID(input.RecipientID),
			Snapshot:    snapshot,
		})
	})
}

// DeleteDelivery позволяет остановить собственную доставку даже после отзыва прав.
func (m *DashboardManager) DeleteDelivery(
	ctx context.Context,
	id uuid.UUID,
) error {
	return m.write(
		ctx,
		id,
		"dashboard.delivery.delete",
		func(q *sqlcgen.Queries) error {
			return q.DeleteDashboardDelivery(
				ctx,
				sqlcgen.DeleteDashboardDeliveryParams{
					DashboardID: accessUUID(id),
					AccountID:   accessActor(ctx),
				},
			)
		},
	)
}

func dashboardDeliveryRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	input DashboardDelivery,
) (models.Recipient, error) {
	row, err := q.DashboardDeliveryTarget(
		ctx,
		sqlcgen.DashboardDeliveryTargetParams{
			CronID:      accessUUID(input.CronID),
			RecipientID: accessUUID(input.RecipientID),
			Actor:       accessActor(ctx),
			PanelAlert:  !input.Snapshot.snapshot(),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Recipient{}, auth.ErrPermissionDenied
	}

	if err != nil {
		return models.Recipient{}, err
	}

	if input.Snapshot.snapshot() && row.NeedDeleteAfterEndOfDay != nil &&
		*row.NeedDeleteAfterEndOfDay {
		return models.Recipient{}, &auth.ValidationError{
			Field:   "recipient_id",
			Code:    "invalid_recipient",
			Message: "Выберите получателя без автоматического удаления сообщений.",
		}
	}

	if row.Type == nil {
		return models.Recipient{}, auth.ErrPermissionDenied
	}

	recipient := models.Recipient{
		Name:       row.Name,
		Type:       models.RecipientType(*row.Type),
		RemotePath: row.RemotePath,
	}

	if row.ChatID != nil && row.ChType != nil {
		recipient.Chat = &models.Chat{ChatID: *row.ChatID, ChType: *row.ChType}
		if row.ThreadID != nil {
			recipient.ThreadID = new(int(*row.ThreadID))
		}
	}

	if row.Subject != nil {
		recipient.Email = &models.EmailTemplate{
			Dest:    row.Dest,
			Copy:    row.Copy,
			Subject: *row.Subject,
			Body:    row.Body,
		}
	}

	return recipient, nil
}
