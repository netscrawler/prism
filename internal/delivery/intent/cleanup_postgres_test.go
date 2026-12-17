package intent

import (
	"context"
	"errors"
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresConfirmedMessagesPersistCleanupWithDelivery(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	ctx := t.Context()
	id := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into runs(id, kind, state) values ($1, 'telegram', 'running')",
		id,
	)
	require.NoError(t, err)

	location, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	ctx = WithRun(ctx, sqlcgen.New(pool), id, nil, location)

	sentAt := time.Date(2026, 12, 16, 20, 59, 0, 0, time.UTC)

	recipient := models.Recipient{
		Type: models.TelegramRecipient, Chat: &models.Chat{ChatID: -10042},
		ThreadID: new(7), NeedDeleteAfterEndOfDay: true,
	}
	sendErr := errors.New("one message failed")

	_, err = TrackMessages(
		WithRecipient(ctx, 0, recipient),
		nil,
		func(context.Context) ([]models.SentMessage, error) {
			return []models.SentMessage{{MessageID: 21, Time: sentAt}}, sendErr
		},
	)
	require.ErrorIs(t, err, sendErr)

	recipient.NeedDeleteAfterEndOfDay = false
	_, err = TrackMessage(
		WithRecipient(ctx, 0, recipient),
		nil,
		func(context.Context) (*models.SentMessage, error) {
			return &models.SentMessage{MessageID: 22, Time: sentAt}, nil
		},
	)
	require.NoError(t, err)

	var (
		chatID   int64
		threadID int
		dueAt    time.Time
		count    int
	)

	err = pool.QueryRow(ctx, `
		select chat_id, thread_id, due_at from delete_obligations
		where source_run_id = $1 and channel = 'tg' and message_id = '21'
	`, id).Scan(&chatID, &threadID, &dueAt)
	require.NoError(t, err)
	require.EqualValues(t, -10042, chatID)
	require.Equal(t, 7, threadID)
	require.WithinDuration(
		t,
		time.Date(2026, 12, 16, 21, 0, 0, 0, time.UTC),
		dueAt,
		0,
	)
	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from delete_obligations").
			Scan(&count),
	)
	require.Equal(t, 1, count)

	_, err = pool.Exec(
		ctx,
		"alter table delete_obligations add check (message_id <> '23')",
	)
	require.NoError(t, err)

	recipient.NeedDeleteAfterEndOfDay = true
	_, err = TrackMessage(
		WithRecipient(ctx, 0, recipient),
		nil,
		func(context.Context) (*models.SentMessage, error) {
			return &models.SentMessage{MessageID: 23, Time: sentAt}, nil
		},
	)
	require.ErrorIs(t, err, ErrJournal)
	require.NoError(t, pool.QueryRow(ctx, `
		select count(*) from delivery_intents where run_id = $1 and state = 'pending'
	`, id).Scan(&count))
	require.Equal(t, 1, count)
}
