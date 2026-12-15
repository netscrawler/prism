package service

import (
	"context"
	"errors"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/shareddelivery"
)

// Import сохраняет подготовленный выключенный DSL и его зависимости от имени ctl.
func (w *ReportWriter) Import(
	ctx context.Context,
	raw []byte,
	recipients []models.Recipient,
	crons []models.Cron,
) error {
	if err := checkCtlActor(ctx); err != nil {
		return err
	}

	apply := func(q *sqlcgen.Queries) error {
		if err := shareddelivery.ImportReportDependencies(
			ctx,
			q,
			recipients,
			crons,
		); err != nil {
			return err
		}

		_, insertErr := w.insert(
			ctx,
			q,
			ReportInput{DSL: raw},
			reportCreateAction,
		)

		return insertErr
	}

	err := db.ExecTx(ctx, w.pool, apply)
	if errors.Is(err, shareddelivery.ErrConcurrentImport) {
		// Веб-ЛК не берёт блокировку импорта. После отката сверяем созданную им сущность.
		err = db.ExecTx(ctx, w.pool, apply)
	}

	return err
}
