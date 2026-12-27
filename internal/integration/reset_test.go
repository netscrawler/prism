package integration

import (
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/service"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresResetBot(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	author, queued := uuid.New(), uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into accounts(id,login,source,role,telegram_id)
    values ($1,'user','local','editor',42)`,
		author,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `insert into runs(id,kind,state,author_id,snapshot)
    values ($1,'test','queued',$2,'{"telegram_chat_id":42}')`, queued, author)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into chats(public_id,chat_id,type,ch_type,membership)
 values ('00000000-0000-0000-0000-000000000001',1,'group','tg','member'),
 ('00000000-0000-0000-0000-000000000002',1,'group','max','member');
 insert into telegram_topics(chat_id,thread_id,name) select id,1,'topic' from chats where ch_type='tg';
 insert into telegram_link_codes(account_id,code_hash,expires_at,created_at)
 select id,'code',now()+interval '1 minute',now() from accounts`,
	)
	require.NoError(t, err)

	reset := func(channel string) {
		t.Helper()
		require.NoError(
			t,
			pgx.BeginFunc(
				ctx,
				pool,
				func(tx pgx.Tx) error { return resetBot(ctx, tx, channel) },
			),
		)
	}
	check := func(query string) {
		t.Helper()

		var ok bool

		require.NoError(t, pool.QueryRow(ctx, query).Scan(&ok))
		require.True(t, ok, query)
	}

	reset("max")
	check(
		"select membership='unknown' and is_active from chats where ch_type='max'",
	)
	check(
		"select membership='member' and is_active from chats where ch_type='tg'",
	)
	check("select count(*)=1 from telegram_topics")
	check("select telegram_id=42 from accounts")
	reset("telegram")
	check(
		"select membership='unknown' and is_active from chats where ch_type='tg'",
	)
	check("select count(*)=0 from telegram_topics")
	check("select count(*)=0 from telegram_link_codes")
	check("select telegram_id is null from accounts")

	run := sqlcgen.Run{
		ID:       pgtype.UUID{Bytes: queued, Valid: true},
		AuthorID: pgtype.UUID{Bytes: author, Valid: true},
		Kind:     "test",
	}
	authorize := func(id int64) error {
		return service.AuthorizeRunAuthor(ctx, sqlcgen.New(pool), run, &id)
	}
	require.NoError(t, authorize(42))
	require.ErrorIs(t, authorize(43), models.ErrNotFound)

	_, err = pool.Exec(ctx, "update accounts set revision=revision+1")
	require.NoError(t, err)
	require.NoError(t, authorize(42))

	q := sqlcgen.New(pool)
	link := func(id int64) {
		t.Helper()

		_, linkErr := q.SetAccountTelegramID(
			ctx,
			sqlcgen.SetAccountTelegramIDParams{
				ID:         run.AuthorID,
				TelegramID: &id,
			},
		)
		require.NoError(t, linkErr)
	}
	link(43)
	require.ErrorIs(t, authorize(42), models.ErrNotFound)

	_, err = q.ClearAccountTelegramID(ctx, run.AuthorID)
	require.NoError(t, err)
	require.ErrorIs(t, authorize(42), models.ErrNotFound)

	link(42)
	reset("telegram")

	_, err = pool.Exec(ctx, "update runs set state='running'")
	require.NoError(t, err)
	require.NoError(t, authorize(42))

	_, err = q.ClearAccountTelegramID(ctx, run.AuthorID)
	require.NoError(t, err)
	require.ErrorIs(t, authorize(42), models.ErrNotFound)
}
