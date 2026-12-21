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
	privileged, err := AuthorizeRunAuthor(ctx, q, run, chatID)
	if err != nil {
		return err
	}

	if run.Kind == string(models.RunKindPreview) ||
		run.Kind == string(models.RunKindTest) && !run.ReportID.Valid {
		return nil
	}

	_, err = store.CheckRunReportAccess(ctx, q, run, privileged)

	return err
}

// AuthorizeRunAuthor проверяет учётку, право режима и актуальную Telegram-привязку.
func AuthorizeRunAuthor(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	chatID *int64,
) (bool, error) {
	perm := auth.PermReportsRead
	switch models.RunKind(run.Kind) {
	case models.RunKindManual, models.RunKindTest, models.RunKindPreview:
		perm = auth.PermReportsWrite
	case models.RunKindWeb, models.RunKindTelegram, models.RunKindView:
	default:
		return true, nil
	}

	if !run.AuthorID.Valid {
		return false, models.ErrNotFound
	}

	author, telegramID, err := auth.ReadRunAuthor(ctx, q, run.AuthorID)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials),
		errors.Is(err, auth.ErrLDAPUnavailable),
		errors.Is(err, auth.ErrPasswordChangeRequired):
		return false, models.ErrNotFound
	case err != nil:
		return false, err
	}

	if !auth.HasPerm(author, perm) ||
		chatID != nil && (telegramID == nil || *telegramID != *chatID) {
		return false, models.ErrNotFound
	}

	return auth.IsEditorOrAdmin(author), nil
}
