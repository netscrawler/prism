package audit

import (
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

func TestPostgresAuditRetention(t *testing.T) {
	t.Parallel()

	const day = 24 * time.Hour

	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")

	for key, age := range map[string]time.Duration{
		"364d": 364 * day,
		"365d": 365 * day,
		"366d": 366 * day,
	} {
		_, err := pool.Exec(ctx, `
			insert into audit_events (created_at, actor_login, method, action, object_type, object_key, result)
			values ($1, 'test', 'system', 'test.action', 'test', $2, 'success')
		`, now.Add(-age), key)
		require.NoError(t, err)
	}

	q := sqlcgen.New(pool)
	deleted, err := purgeExpired(ctx, q, now, 366*day)
	require.NoError(t, err)
	require.Zero(t, deleted)

	deleted, err = purgeExpired(ctx, q, now, MinRetention)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)

	var keys []string

	err = pool.QueryRow(ctx, "select array_agg(object_key order by object_key) from audit_events").
		Scan(&keys)
	require.NoError(t, err)
	require.Equal(t, []string{"364d", "365d"}, keys)
}
