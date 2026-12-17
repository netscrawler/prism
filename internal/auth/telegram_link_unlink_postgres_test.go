package auth

import (
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresUnlinkTelegramCancelsOnlyQueuedPrivateDeliveries(
	t *testing.T,
) {
	t.Run("self", func(t *testing.T) {
		checkUnlinkTelegramCancelsQueuedDeliveries(t, false)
	})
	t.Run("admin", func(t *testing.T) {
		checkUnlinkTelegramCancelsQueuedDeliveries(t, true)
	})
}

func checkUnlinkTelegramCancelsQueuedDeliveries(t *testing.T, byAdmin bool) {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	accountID, otherID, sessionID := uuid.New(), uuid.New(), uuid.New()
	actorID, actorLogin := accountID, "editor"

	if byAdmin {
		actorID, actorLogin = otherID, "admin"
	}

	ctx := audit.WithActor(t.Context(), audit.Actor{
		ID: actorID, Login: actorLogin, Method: audit.MethodSession,
	})

	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, source, role, telegram_id)
		values ($1, 'editor', 'local', 'editor', 123),
		       ($2, 'admin', 'local', 'admin', 456)
	`, accountID, otherID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into sessions (id, account_id, token_hash, csrf_token, created_at, last_request_at)
		values ($1, $2, decode('01', 'hex'), 'csrf', now(), now())
	`, sessionID, actorID)
	require.NoError(t, err)

	const personal = `{"telegram_chat_id":123}`

	runs := []struct {
		name, kind, before, snapshot string
		author                       uuid.UUID
		after                        string
	}{
		{"own report", "telegram", "queued", personal, accountID, "cancelled"},
		{"own test", "test", "queued", personal, accountID, "cancelled"},
		{"own web Telegram", "web", "queued", personal, accountID, "cancelled"},
		{"own web file", "web", "queued", "{}", accountID, "queued"},
		{"without chat", "test", "queued", "{}", accountID, "queued"},
		{"production", "manual", "queued", personal, accountID, "queued"},
		{
			"other author",
			"telegram",
			"queued",
			`{"telegram_chat_id":456}`,
			otherID,
			"queued",
		},
		{"started", "telegram", "running", personal, accountID, "running"},
		{"finished", "telegram", "succeeded", personal, accountID, "succeeded"},
	}

	for _, run := range runs {
		_, err := pool.Exec(ctx, `
			insert into runs (id, kind, state, report_id, report_name, author_id, snapshot)
			values ($1, $2, $3, $1, $4, $5, $6)
		`, uuid.New(), run.kind, run.before, run.name, run.author, run.snapshot)
		require.NoError(t, err, run.name)
	}

	sessions := NewSessions(pool)
	if byAdmin {
		actor := Principal{AccountID: actorID, SessionID: sessionID}
		require.NoError(
			t,
			sessions.AdminUnlinkTelegram(ctx, actor, accountID, 1),
		)
	} else {
		require.NoError(t, sessions.UnlinkTelegram(ctx, accountID, sessionID))
	}

	for _, run := range runs {
		var (
			state, code string
			finished    bool
		)

		err := pool.QueryRow(ctx, `
			select state, coalesce(error_code, ''), finished_at is not null
			from runs where report_name = $1
		`, run.name).Scan(&state, &code, &finished)
		require.NoError(t, err, run.name)
		require.Equal(t, run.after, state, run.name)

		if run.after == "cancelled" {
			require.Equal(t, "telegram_unlinked", code, run.name)
			require.True(t, finished, run.name)
		}
	}
}
