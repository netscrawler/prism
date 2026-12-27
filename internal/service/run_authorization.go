package service

import (
	"context"
	"encoding/json"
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

// AuthorizeRunAuthor проверяет учётку, право режима и актуальность назначения.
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

	if run.Kind == string(models.RunKindWeb) {
		return authorizeWebRecipient(ctx, q, run, author, telegramID, chatID)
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

func authorizeWebRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	author auth.Principal,
	telegramID, chatID *int64,
) error {
	var snapshot struct {
		Version    string             `json:"recipient_version"`
		FileOnly   bool               `json:"file_only"`
		Recipients []models.Recipient `json:"recipients"`
	}

	if json.Unmarshal(run.Snapshot, &snapshot) != nil {
		return models.ErrNotFound
	}

	if snapshot.FileOnly && chatID == nil {
		return nil
	}

	if snapshot.Version == "" || len(snapshot.Recipients) != 1 {
		return models.ErrNotFound
	}

	recipient, err := auth.ResolvePersonalRecipient(
		ctx,
		q,
		author.AccountID,
		author.Email,
		telegramID,
	)
	if err != nil {
		return err
	}

	target := snapshot.Recipients[0]
	version := recipient.Versions.Email

	if chatID != nil {
		version = recipient.Versions.Telegram

		if telegramID == nil || *telegramID != *chatID ||
			target.Type != models.TelegramRecipient || target.Chat == nil ||
			target.Chat.ChatID != *chatID || target.ThreadID != nil {
			return models.ErrNotFound
		}
	} else {
		email := target.Email
		if target.Type != models.EmailRecipient || email == nil ||
			len(email.Dest) != 1 || email.Dest[0] != recipient.Address ||
			len(email.Copy) != 0 {
			return models.ErrNotFound
		}
	}

	if version == nil || *version != snapshot.Version {
		return models.ErrNotFound
	}

	return nil
}
