package db_test

import (
	"testing"

	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestDashboardVersionsKeyWithoutRun(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	reportID, runID := uuid.New(), uuid.New()

	const insert = `
		insert into dashboard_versions
			(report_id, node_id, run_id, params, html_path, size_bytes, script_hashes, click_map, defaults)
		values ($1, $2, $3, '{}', 'version.html', 1, '{}', '{}', true)
	`

	_, err := pool.Exec(t.Context(), insert, reportID, "first", runID)
	require.NoError(t, err)

	_, err = pool.Exec(t.Context(), insert, reportID, "second", runID)
	require.NoError(t, err)

	_, err = pool.Exec(t.Context(), insert, reportID, "first", runID)

	var pgErr *pgconn.PgError

	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23505", pgErr.Code)
}
