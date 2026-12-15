package shareddelivery

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrConcurrentImport = errors.New(
	"shared entity created during report import",
)

// ImportReportDependencies переиспользует совпавшие сущности или создаёт новые в транзакции отчёта.
func ImportReportDependencies(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipients []models.Recipient,
	crons []models.Cron,
) error {
	if len(recipients)+len(crons) == 0 {
		return nil
	}

	// Два импорта могут перечислять общие сущности в разном порядке.
	if err := q.LockReportImport(ctx); err != nil {
		return fmt.Errorf("lock report import: %w", err)
	}

	for _, recipient := range recipients {
		if err := importRecipient(ctx, q, recipient); err != nil {
			return fmt.Errorf("recipient %q: %w", recipient.Name, err)
		}
	}

	for _, cron := range crons {
		if err := importCron(ctx, q, cron); err != nil {
			return fmt.Errorf("cron %q: %w", cron.Name, err)
		}
	}

	return nil
}

func importCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	cron models.Cron,
) error {
	eventType, err := importInt32(cron.EventType)
	if err != nil {
		return err
	}

	row, err := q.LockCronForReportImport(ctx, cron.Name)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return createImportedEntity(ctx, q, Cron, WriteInput{Cron: CronInput{
			Name: cron.Name, Cron: cron.Cron, Description: &cron.Description,
			Enabled: &cron.IsActive, EventType: &eventType,
		}})

	case err != nil:
		return err
	case row.Cron != cron.Cron || row.IsActive != cron.IsActive ||
		row.EventType != eventType || valueOf(row.Description) != cron.Description:
		return ErrKeyConflict
	default:
		return nil
	}
}

func importChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	chat models.Chat,
) (string, error) {
	channel := cmp.Or(chat.ChType, models.ChatTypeTg)
	key := strconv.FormatInt(chat.ChatID, 10)

	id, err := getOrCreateImportChat(ctx, q, chat, channel, key)
	if err != nil {
		return "", fmt.Errorf("chat %s/%s: %w", channel, key, err)
	}

	return id, nil
}

func getOrCreateImportChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	chat models.Chat,
	channel, key string,
) (string, error) {
	row, err := q.LockChatForReportImport(
		ctx,
		sqlcgen.LockChatForReportImportParams{
			ChatID: chat.ChatID, ChType: channel,
		},
	)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		created, createErr := createEntity(
			ctx,
			q,
			Chat,
			WriteInput{Chat: ChatInput{
				ChatID:      key,
				Channel:     channel,
				Type:        chat.Type,
				Title:       chat.Title,
				Description: chat.Description,
				Active:      &chat.IsActive,
			}},
		)

		return created.ID.String(), importConflict(createErr)

	case err != nil:
		return "", err
	case row.Type != chat.Type || !equalPointer(row.Title, chat.Title) ||
		!equalPointer(row.Description, chat.Description) || row.IsActive != chat.IsActive:
		return "", ErrKeyConflict
	default:
		return uuid.UUID(row.PublicID.Bytes).String(), nil
	}
}

func importRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient models.Recipient,
) error {
	input := RecipientInput{
		Name:         recipient.Name,
		Type:         string(recipient.Type),
		RemotePath:   recipient.RemotePath,
		legacyConfig: recipient.Config,
	}
	if len(input.legacyConfig) == 0 ||
		bytes.Equal(input.legacyConfig, []byte("null")) {
		input.legacyConfig = []byte("{}")
	}

	id, err := q.LockRecipientForReportImport(ctx, input.Name)
	found := err == nil

	if !found && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	if recipient.Chat != nil {
		chatID, chatErr := importChat(ctx, q, *recipient.Chat)
		if chatErr != nil {
			return chatErr
		}

		input.ChatID = &chatID
	}

	if recipient.ThreadID != nil {
		thread, threadErr := importInt32(*recipient.ThreadID)
		if threadErr != nil {
			return threadErr
		}

		input.ThreadID = &thread
	}

	if validChannel(input.Type) || recipient.NeedDeleteAfterEndOfDay {
		input.NeedDeleteAfterEndOfDay = &recipient.NeedDeleteAfterEndOfDay
	}

	if email := recipient.Email; email != nil {
		input.Email = &Email{
			Dest:    email.Dest,
			Copy:    email.Copy,
			Subject: email.Subject,
			Body:    email.Body,
		}
	}

	if !found {
		return createImportedEntity(
			ctx,
			q,
			Recipient,
			WriteInput{Recipient: input},
		)
	}

	row, err := q.GetRecipientForReportImport(
		ctx,
		sqlcgen.GetRecipientForReportImportParams{
			ID: id, Config: input.legacyConfig,
		},
	)
	if err != nil {
		return err
	}

	if !sameImportRecipient(row, input) {
		return ErrKeyConflict
	}

	return nil
}

func sameImportRecipient(
	row sqlcgen.GetRecipientForReportImportRow,
	input RecipientInput,
) bool {
	var chatID *string

	if row.ChatPublicID.Valid {
		chatID = new(uuid.UUID(row.ChatPublicID.Bytes).String())
	}

	if !row.ConfigMatches || valueOf(row.Type) != input.Type ||
		!equalPointer(
			chatID,
			input.ChatID,
		) || !equalPointer(row.ThreadID, input.ThreadID) ||
		valueOf(
			row.NeedDeleteAfterEndOfDay,
		) != valueOf(
			input.NeedDeleteAfterEndOfDay,
		) ||
		!equalPointer(row.RemotePath, input.RemotePath) {
		return false
	}

	if input.Email == nil {
		return row.Subject == nil
	}

	return row.Subject != nil && *row.Subject == input.Email.Subject &&
		slices.Equal(
			row.Dest,
			input.Email.Dest,
		) && slices.Equal(row.Copy, input.Email.Copy) &&
		equalPointer(row.Body, input.Email.Body)
}

func createImportedEntity(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	input WriteInput,
) error {
	_, err := createEntity(ctx, q, kind, input)

	return importConflict(err)
}

func importConflict(err error) error {
	if isKeyConflict(err) {
		return ErrConcurrentImport
	}

	return err
}

func importInt32(value int) (int32, error) {
	converted, err := strconv.ParseInt(strconv.Itoa(value), 10, 32)

	return int32(converted), err
}

func valueOf[T any](value *T) (zero T) {
	if value != nil {
		return *value
	}

	return zero
}

func equalPointer[T comparable](left, right *T) bool {
	if left == nil || right == nil {
		return left == right
	}

	return *left == *right
}
