package shareddelivery

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func writeEntity(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id pgtype.UUID,
	before *storedEntity,
	input WriteInput,
	usage Usage,
) error {
	switch kind {
	case Recipient:
		return writeRecipient(ctx, q, id, before, input.Recipient)
	case Chat:
		return writeChat(ctx, q, id, before, input.Chat, usage)
	case Cron:
		return writeCron(ctx, q, id, before, input.Cron)
	default:
		return fmt.Errorf("unknown shared entity kind %q", kind)
	}
}

func writeChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	before *storedEntity,
	input ChatInput,
	usage Usage,
) error {
	chatID, err := input.validate()
	if err != nil {
		return err
	}

	if before == nil {
		return immutableKey("/chat_id")
	}

	if input.Channel != *before.Channel {
		if usage.Incomplete ||
			(usage.Recipients != nil && len(*usage.Recipients) != 0) {
			return &ValidationError{Fields: []FieldError{
				{
					Path:    "/channel",
					Code:    "incompatible_channel",
					Message: "Channel must match the recipients using this chat",
				},
			}}
		}

		return immutableKey("/channel")
	}

	if strconv.FormatInt(chatID, 10) != *before.ChatID {
		return immutableKey("/chat_id")
	}

	return q.UpdateChat(ctx, sqlcgen.UpdateChatParams{
		PublicID:    id,
		Type:        input.Type,
		Title:       input.Title,
		Description: input.Description,
		IsActive:    *input.Active,
	})
}

func writeCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	before *storedEntity,
	input CronInput,
) error {
	if before != nil && input.Name != *before.Name {
		return immutableKey("/name")
	}

	if err := input.validate(before == nil); err != nil {
		return err
	}

	if before == nil {
		_, err := q.CreateCron(ctx, sqlcgen.CreateCronParams{
			PublicID:    id,
			Name:        input.Name,
			Cron:        input.Cron,
			Description: input.Description,
			IsActive:    *input.Enabled,
			EventType:   *input.EventType,
		})

		return err
	}

	return q.UpdateCron(ctx, sqlcgen.UpdateCronParams{
		PublicID: id, Cron: input.Cron, Description: input.Description,
		IsActive: *input.Enabled, EventType: *input.EventType,
	})
}

func writeRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	before *storedEntity,
	input RecipientInput,
) error {
	if before != nil && input.Name != *before.Name {
		return immutableKey("/name")
	}

	chatID, err := input.validate(ctx, q, before == nil)
	if err != nil {
		return err
	}

	if input.ThreadID != nil && *input.ThreadID > 0 &&
		!sameTopic(before, input) {
		_, err = q.LockOpenTelegramTopic(
			ctx,
			sqlcgen.LockOpenTelegramTopicParams{
				ChatID: *chatID, ThreadID: *input.ThreadID,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			var invalid ValidationError

			invalid.add("/thread_id", "Choose an open topic of this chat")

			return &invalid
		}

		if err != nil {
			return err
		}
	}

	// При правке без просмотра чата не сбрасываем скрытую тему.
	if sameChat(before, input) &&
		before.ThreadID == nil &&
		input.ThreadID == nil {
		input.ThreadID = before.hiddenThread
	}

	var emailID *int32

	if input.Email != nil {
		rowID, emailErr := q.CreateEmailTemplate(
			ctx,
			sqlcgen.CreateEmailTemplateParams{
				Dest:    input.Email.Dest,
				Copy:    input.Email.Copy,
				Subject: input.Email.Subject,
				Body:    input.Email.Body,
			},
		)
		if emailErr != nil {
			return emailErr
		}

		emailID = &rowID
	}

	if before == nil {
		_, err = q.CreateRecipient(ctx, sqlcgen.CreateRecipientParams{
			PublicID:                id,
			Name:                    input.Name,
			Type:                    &input.Type,
			ChatID:                  chatID,
			EmailID:                 emailID,
			ThreadID:                input.ThreadID,
			RemotePath:              input.RemotePath,
			NeedDeleteAfterEndOfDay: input.NeedDeleteAfterEndOfDay,
		})

		return err
	}

	if lockErr := lockEmailTemplate(ctx, q, before.emailID); lockErr != nil {
		return lockErr
	}

	err = q.UpdateRecipient(ctx, sqlcgen.UpdateRecipientParams{
		PublicID:                id,
		Type:                    &input.Type,
		ChatID:                  chatID,
		EmailID:                 emailID,
		ThreadID:                input.ThreadID,
		RemotePath:              input.RemotePath,
		NeedDeleteAfterEndOfDay: input.NeedDeleteAfterEndOfDay,
	})
	if err != nil {
		return err
	}

	if before.emailID != nil {
		return q.DeleteUnusedEmailTemplate(ctx, *before.emailID)
	}

	return nil
}

// Старая пара допустима даже при неполном списке тем.
func sameTopic(before *storedEntity, input RecipientInput) bool {
	return sameChat(before, input) && before.ThreadID != nil &&
		*before.ThreadID == *input.ThreadID
}

func sameChat(before *storedEntity, input RecipientInput) bool {
	if before == nil || before.ChatID == nil || input.ChatID == nil {
		return false
	}

	id, err := uuid.Parse(*input.ChatID)

	return err == nil && id.String() == *before.ChatID
}

func deleteEntity(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id pgtype.UUID,
	emailID *int32,
) error {
	switch kind {
	case Recipient:
		if err := lockEmailTemplate(ctx, q, emailID); err != nil {
			return err
		}

		if err := q.DeleteRecipient(ctx, id); err != nil {
			return err
		}

		if emailID != nil {
			return q.DeleteUnusedEmailTemplate(ctx, *emailID)
		}

		return nil

	case Chat:
		return q.DeleteManagedChat(ctx, id)
	case Cron:
		return q.DeleteCron(ctx, id)
	default:
		return fmt.Errorf("unknown shared entity kind %q", kind)
	}
}

// lockEmailTemplate сериализует удаление последней ссылки на старый общий шаблон.
func lockEmailTemplate(
	ctx context.Context,
	q *sqlcgen.Queries,
	emailID *int32,
) error {
	if emailID == nil {
		return nil
	}

	_, err := q.LockEmailTemplate(ctx, *emailID)

	return err
}
