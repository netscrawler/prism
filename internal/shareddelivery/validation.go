package shareddelivery

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"prism/internal/db/sqlcgen"
	"prism/internal/keys"
	"prism/internal/models"
	"prism/internal/pkg/text"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/robfig/cron/v3"
)

type FieldError struct {
	Path    string
	Code    string
	Message string
}

type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string { return "invalid shared entity" }

func (e *ValidationError) add(path, message string) {
	e.Fields = append(
		e.Fields,
		FieldError{Path: path, Code: "invalid", Message: message},
	)
}

func (e *ValidationError) checkText(path string, value *string) {
	if value != nil && strings.ContainsRune(*value, 0) {
		e.add(path, "NUL is not allowed in text")
	}
}

func (e *ValidationError) err() error {
	if len(e.Fields) != 0 {
		return e
	}

	return nil
}

func immutableKey(path string) error {
	return &ValidationError{Fields: []FieldError{{
		Path: path, Code: "immutable", Message: "Entity key is immutable",
	}}}
}

func validChannel(channel string) bool {
	return channel == models.ChatTypeTg || channel == models.ChatTypeMax
}

var chatIDPattern = regexp.MustCompile(`^-?\d+$`)

func (in ChatInput) validate() (int64, error) {
	var invalid ValidationError

	id, err := strconv.ParseInt(in.ChatID, 10, 64)
	if err != nil || !chatIDPattern.MatchString(in.ChatID) {
		invalid.add(
			"/chat_id",
			"Chat ID must be a signed 64-bit integer string",
		)
	}

	if !validChannel(in.Channel) {
		invalid.add("/channel", "Expected tg or max")
	}

	if strings.TrimSpace(in.Type) == "" ||
		utf8.RuneCountInString(in.Type) > 50 {
		invalid.add("/type", "Chat type must contain 1–50 characters")
	}

	if in.Title != nil && utf8.RuneCountInString(*in.Title) > 255 {
		invalid.add("/title", "Chat title must contain at most 255 characters")
	}

	invalid.checkText("/type", &in.Type)
	invalid.checkText("/title", in.Title)
	invalid.checkText("/description", in.Description)

	if in.Active == nil {
		invalid.add("/active", "Chat active flag is required")
	}

	return id, invalid.err()
}

// CheckCron разбирает расписание и добавляет ошибку поля для записи или предпросмотра.
func (e *ValidationError) CheckCron(expression string) cron.Schedule {
	schedule, err := models.ParseCron(expression)
	switch {
	case errors.Is(err, models.ErrImpossibleCronDate):
		e.Fields = append(e.Fields, FieldError{
			Path: "/cron", Code: "impossible_date",
			Message: "Указанной даты нет. Измените день месяца или месяц.",
		})

	case err != nil:
		e.add("/cron", "Invalid cron expression")
	}

	return schedule
}

func (in CronInput) validate(create bool) error {
	var invalid ValidationError

	if create {
		if err := keys.Validate(in.Name); err != nil {
			invalid.add("/name", err.Error())
		}

		if in.Name == "Очистка сообщений" {
			invalid.add(
				"/name",
				"Имя зарезервировано для служебного расписания.",
			)
		}
	}

	invalid.CheckCron(in.Cron)

	invalid.checkText("/description", in.Description)

	if in.Enabled == nil {
		invalid.add("/enabled", "Cron enabled flag is required")
	}

	return invalid.err()
}

func (in RecipientInput) validate(
	ctx context.Context,
	q *sqlcgen.Queries,
	create bool,
) (*int32, error) {
	var invalid ValidationError

	if create {
		if err := keys.Validate(in.Name); err != nil {
			invalid.add("/name", err.Error())
		}
	}

	var chatID *int32

	switch models.RecipientType(in.Type) {
	case models.TelegramRecipient, models.MaxRecipient:
		chat, err := in.validateMessenger(ctx, q, &invalid)
		if err != nil {
			return nil, err
		}

		chatID = &chat.ID

	case models.EmailRecipient:
		in.validateEmail(&invalid)
	case models.SambaRecipient:
		if in.RemotePath == nil || strings.TrimSpace(*in.RemotePath) == "" {
			invalid.add("/remote_path", "Remote path is required for SMB")
		}

		invalid.checkText("/remote_path", in.RemotePath)

	default:
		invalid.add("/type", "Expected tg, max, email or smb")
	}

	if !validChannel(in.Type) {
		if in.ChatID != nil {
			invalid.add("/chat_id", "Chat applies only to tg and max")
		}

		if in.ThreadID != nil {
			invalid.add("/thread_id", "Thread applies only to tg and max")
		}

		if in.NeedDeleteAfterEndOfDay != nil {
			invalid.add(
				"/need_delete_after_end_of_day",
				"Message deletion applies only to tg and max",
			)
		}
	}

	if in.Type != string(models.EmailRecipient) && in.Email != nil {
		invalid.add("/email", "Template applies only to email")
	}

	if in.Type != string(models.SambaRecipient) && in.RemotePath != nil {
		invalid.add("/remote_path", "Remote path applies only to SMB")
	}

	return chatID, invalid.err()
}

func (in RecipientInput) validateMessenger(
	ctx context.Context,
	q *sqlcgen.Queries,
	invalid *ValidationError,
) (sqlcgen.FindChatForRecipientRow, error) {
	if in.ThreadID != nil {
		if *in.ThreadID < 0 {
			invalid.add("/thread_id", "Thread ID must be nonnegative")
		} else if in.Type == models.ChatTypeMax && *in.ThreadID != 0 {
			invalid.add("/thread_id", "Max does not support threads")
		}
	}

	if in.NeedDeleteAfterEndOfDay == nil {
		invalid.add(
			"/need_delete_after_end_of_day",
			"Message deletion flag is required",
		)
	}

	if in.ChatID == nil {
		invalid.add("/chat_id", "Chat is required")

		return sqlcgen.FindChatForRecipientRow{}, nil
	}

	id, parseErr := uuid.Parse(*in.ChatID)
	if parseErr != nil {
		invalid.add("/chat_id", "Expected a chat UUID")

		return sqlcgen.FindChatForRecipientRow{}, invalid.err()
	}

	row, err := q.FindChatForRecipient(
		ctx,
		pgtype.UUID{Bytes: id, Valid: true},
	)
	if err == nil {
		rights, checkErr := q.CheckSharedActions(
			ctx,
			sqlcgen.CheckSharedActionsParams{
				Actor:    actorID(ctx),
				ID:       publicID(id),
				Resource: string(Chat),
			},
		)
		if checkErr != nil {
			return row, checkErr
		}

		if rights.Mask&2 == 0 ||
			(in.ThreadID != nil && *in.ThreadID > 0 && rights.Mask&1 == 0) {
			err = pgx.ErrNoRows
		}
	}

	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.ChType != in.Type) {
		invalid.add(
			"/chat_id",
			"Chat must exist and match the recipient channel",
		)

		return sqlcgen.FindChatForRecipientRow{}, nil
	}

	if err != nil {
		return row, err
	}

	return row, nil
}

func (in RecipientInput) validateEmail(invalid *ValidationError) {
	if in.Email == nil {
		invalid.add("/email", "Email template is required")

		return
	}

	if len(in.Email.Dest) == 0 || containsInvalidAddress(in.Email.Dest) {
		invalid.add(
			"/email/dest",
			"A nonempty list of email addresses is required",
		)
	}

	if containsInvalidAddress(in.Email.Copy) {
		invalid.add("/email/copy", "Expected valid email addresses")
	}

	if strings.TrimSpace(in.Email.Subject) == "" {
		invalid.add("/email/subject", "Email subject is required")
	} else if _, err := text.ParseTemplate(in.Email.Subject); err != nil || strings.ContainsAny(in.Email.Subject, "\r\n\x00") {
		invalid.add("/email/subject", "Invalid email template")
	}

	if in.Email.Body != nil {
		if _, err := text.ParseTemplate(
			*in.Email.Body,
		); err != nil ||
			strings.ContainsRune(*in.Email.Body, 0) {
			invalid.add("/email/body", "Invalid email template")
		}
	}
}

func containsInvalidAddress(addresses []string) bool {
	for _, address := range addresses {
		mailbox, err := mail.ParseAddress(address)
		if err != nil || mailbox.Address != address ||
			strings.ContainsAny(address, "\r\n\x00") {
			return true
		}
	}

	return false
}
