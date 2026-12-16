// Package intent records each report delivery and its confirmed outcome.
package intent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/delivery/guard"
	"support_bot/internal/delivery/outcome"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrJournal means the run must stop delivering because an intent could not be saved.
var ErrJournal = errors.New("delivery intent journal unavailable")

type (
	runKey       struct{}
	recipientKey struct{}
)

type run struct {
	q            *sqlcgen.Queries
	id           uuid.UUID
	recipientIDs []int32
	err          error
	confirmed    int
}

type destination struct {
	journal *run
	target  target
	id      *int32
}

type target struct {
	Channel   models.RecipientType `json:"channel"`
	Addresses []string             `json:"addresses,omitempty"`
	ChatID    string               `json:"chat_id,omitempty"`
	ThreadID  *int                 `json:"thread_id,omitempty"`
}

// WithRun attaches a journal to sequential dispatches of the given run.
func WithRun(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	recipientIDs []int32,
) context.Context {
	return context.WithValue(
		ctx,
		runKey{},
		&run{q: q, id: id, recipientIDs: recipientIDs},
	)
}

// WithRecipient associates subsequent calls with the snapshotted address and recipient.
func WithRecipient(
	ctx context.Context,
	index int,
	r models.Recipient,
) context.Context {
	journal, ok := ctx.Value(runKey{}).(*run)
	if !ok {
		return ctx
	}

	d := destination{journal: journal, target: target{Channel: r.Type}}
	if index < len(journal.recipientIDs) {
		d.id = &journal.recipientIDs[index]
	}

	switch r.Type {
	case models.TelegramRecipient, models.MaxRecipient:
		if r.Chat != nil {
			d.target.ChatID, d.target.ThreadID = strconv.FormatInt(
				r.Chat.ChatID,
				10,
			), r.ThreadID
		}

	case models.EmailRecipient:
		if r.Email != nil {
			d.target.Addresses = slices.Concat(r.Email.Dest, r.Email.Copy)
		}

	case models.SambaRecipient:
		if r.RemotePath != nil {
			d.target.Addresses = []string{*r.RemotePath}
		}
	}

	return context.WithValue(ctx, recipientKey{}, d)
}

// Confirmed returns the number of journaled operations confirmed as sent.
func Confirmed(ctx context.Context) int {
	if journal, ok := ctx.Value(runKey{}).(*run); ok {
		return journal.confirmed
	}

	return 0
}

// Blocked reports cancellation, revoked access, or a previous journal failure.
func Blocked(ctx context.Context) error {
	if journal, ok := ctx.Value(runKey{}).(*run); ok && journal.err != nil {
		return journal.err
	}

	if _, denied := guard.Outcome(ctx); denied != nil {
		return denied
	}

	return ctx.Err()
}

// Track persists the intent before invoking send and records its result afterwards.
func Track(
	ctx context.Context,
	files []models.Data,
	send func(context.Context) ([]string, error),
) error {
	if err := Blocked(ctx); err != nil {
		return err
	}

	d, ok := ctx.Value(recipientKey{}).(destination)
	if !ok {
		_, err := send(ctx)

		return err
	}

	journal := d.journal
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	if err := journal.begin(ctx, id, d, files); err != nil {
		journal.err = fmt.Errorf("%w: %w", ErrJournal, err)

		return journal.err
	}

	err := guard.Check(ctx)

	var externalIDs []string

	if err == nil {
		externalIDs, err = send(ctx)
	}

	if err == nil {
		journal.confirmed++
	}

	if storeErr := journal.finish(ctx, id, externalIDs, err); storeErr != nil {
		journal.err = fmt.Errorf("%w: %w", ErrJournal, storeErr)
		if err == nil {
			journal.err = outcome.MarkUnknown(journal.err)
		}

		return errors.Join(err, journal.err)
	}

	return err
}

func (j *run) begin(
	ctx context.Context, id pgtype.UUID, d destination, files []models.Data,
) error {
	raw, err := json.Marshal(d.target)
	if err != nil {
		return err
	}

	ids := make([]pgtype.UUID, 0, len(files))
	for _, file := range files {
		if file.ArtifactID == uuid.Nil {
			return errors.New("delivery artifact has no published ID")
		}

		ids = append(ids, pgtype.UUID{Bytes: file.ArtifactID, Valid: true})
	}

	n, err := j.q.InsertDeliveryIntent(ctx, sqlcgen.InsertDeliveryIntentParams{
		ID:          id,
		RunID:       pgtype.UUID{Bytes: j.id, Valid: true},
		RecipientID: d.id,
		Target:      raw,
		ArtifactIds: ids,
	})
	if err == nil && n != 1 {
		return errors.New("delivery run is no longer running")
	}

	return err
}

func (j *run) finish(
	ctx context.Context,
	id pgtype.UUID,
	externalIDs []string,
	sendErr error,
) error {
	result := sqlcgen.FinishDeliveryIntentParams{ID: id}
	switch outcome.Of(sendErr) {
	case outcome.Sent:
		result.State = "sent"
	case outcome.NotSent:
		result.State, result.ErrorCode = "failed", new("delivery_failed")
	default:
		result.State, result.ErrorCode = "unknown", new("delivery_unknown")
	}

	if len(externalIDs) > 0 {
		var err error

		result.ExternalIds, err = json.Marshal(externalIDs)
		if err != nil {
			return err
		}
	}

	// An in-flight send can be confirmed after the run context is cancelled.
	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		5*time.Second,
	)
	defer cancel()

	n, err := j.q.FinishDeliveryIntent(ctx, result)
	if err == nil && n != 1 {
		return errors.New("delivery intent is no longer pending")
	}

	return err
}

// TrackMessage records the result of sending one chat message.
func TrackMessage(
	ctx context.Context,
	files []models.Data,
	send func(context.Context) (*models.SentMessage, error),
) (*models.SentMessage, error) {
	var msg *models.SentMessage

	err := Track(ctx, files, func(ctx context.Context) ([]string, error) {
		var err error

		msg, err = send(ctx)

		if msg == nil {
			return nil, err
		}

		return messageIDs([]models.SentMessage{*msg}), err
	})

	return msg, err
}

// TrackMessages records one operation that can return several chat messages.
func TrackMessages(
	ctx context.Context,
	files []models.Data,
	send func(context.Context) ([]models.SentMessage, error),
) ([]models.SentMessage, error) {
	var msgs []models.SentMessage

	err := Track(ctx, files, func(ctx context.Context) ([]string, error) {
		var err error

		msgs, err = send(ctx)

		return messageIDs(msgs), err
	})

	return msgs, err
}

func messageIDs(msgs []models.SentMessage) []string {
	ids := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		if msg.MessageIDStr != nil && *msg.MessageIDStr != "" {
			ids = append(ids, *msg.MessageIDStr)
		} else if msg.MessageID != 0 {
			ids = append(ids, strconv.Itoa(msg.MessageID))
		}
	}

	return ids
}
