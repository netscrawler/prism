package service

import (
	"context"
	"errors"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/store"
)

// AuthorizeRun проверяет актуальное право на исполнение без блокировки строк.
func AuthorizeRun(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	chatID *int64,
) error {
	err := AuthorizeRunAuthor(ctx, q, run, chatID)
	if err != nil {
		return err
	}

	if run.Kind == string(models.RunKindPreview) ||
		run.Kind == string(models.RunKindTest) && !run.ReportID.Valid {
		return nil
	}

	_, err = store.CheckRunReportAccess(ctx, q, run, false)

	return err
}

// AuthorizeRunAuthor проверяет учётку, право режима и актуальную Telegram-привязку.
func AuthorizeRunAuthor(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	chatID *int64,
) error {
	perm := auth.PermReportsRead
	switch models.RunKind(run.Kind) {
	case models.RunKindManual, models.RunKindTest, models.RunKindPreview:
		perm = auth.PermReportsWrite
	case models.RunKindWeb, models.RunKindTelegram, models.RunKindView:
	default:
		return nil
	}

	if !run.AuthorID.Valid {
		return models.ErrNotFound
	}

	author, telegramID, err := auth.ReadRunAuthor(ctx, q, run.AuthorID)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials),
		errors.Is(err, auth.ErrLDAPUnavailable),
		errors.Is(err, auth.ErrPasswordChangeRequired):
		return models.ErrNotFound
	case err != nil:
		return err
	}

	if !auth.HasPerm(author, perm) {
		return models.ErrNotFound
	}

	if chatID == nil || telegramID != nil && *telegramID == *chatID {
		return nil
	}

	if telegramID != nil {
		return models.ErrNotFound
	}

	allowed, err := q.QueuedBeforeTelegramReset(
		ctx,
		sqlcgen.QueuedBeforeTelegramResetParams{
			RunID: run.ID, AuthorID: run.AuthorID, ChatID: *chatID,
		},
	)
	if err != nil {
		return err
	}

	if !allowed {
		return models.ErrNotFound
	}

	return nil
}
