package artifact

import (
	"os"
	"path/filepath"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardRetentionPrunesAndReclaimsQuota(t *testing.T) {
	const defaultVersions = 200

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	root := t.TempDir()
	store := NewStore(pool, root, defaultVersions+1)
	require.NoError(t, store.Prepare())

	reportID := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into reports (id, name, dsl) values ($1,'history',$2)",
		reportID,
		`{"schema_version":2,"name":"history"}`,
	)
	require.NoError(t, err)

	publish := func(node string, runID uuid.UUID, contents string) error {
		return store.PublishDashboard(ctx, sqlcgen.InsertDashboardVersionParams{
			ReportID:     pgtype.UUID{Bytes: reportID, Valid: true},
			RunID:        pgtype.UUID{Bytes: runID, Valid: true},
			NodeID:       node,
			Params:       []byte("{}"),
			ClickMap:     []byte("{}"),
			ScriptHashes: []string{},
		}, []byte(contents))
	}

	stored := func(node string, runID uuid.UUID) string {
		return filepath.Join(
			root,
			dashboardDir,
			reportID.String(),
			node,
			runID.String()+".html",
		)
	}

	var runs [defaultVersions]uuid.UUID

	for i := range runs {
		runs[i] = uuid.New()
		require.NoError(t, publish("first", runs[i], "a"))
	}

	other := uuid.New()
	require.NoError(t, publish("second", other, "b"))
	require.ErrorIs(
		t,
		publish("first", uuid.New(), "too large"),
		ErrStorageFull,
	)
	require.FileExists(t, stored("first", runs[0]))

	latest := uuid.New()
	require.NoError(t, publish("first", latest, "c"))
	require.NoFileExists(t, stored("first", runs[0]))
	require.FileExists(t, stored("first", latest))
	require.FileExists(t, stored("second", other))

	checkQuota := func(wantFirst, wantTotal int) {
		t.Helper()

		var first, total, used int

		require.NoError(t, pool.QueryRow(ctx, `
			select count(*) filter (where node_id = 'first'), count(*),
			       (select used_bytes from storage_usage where id = 1)
			from dashboard_versions
		`).Scan(&first, &total, &used))
		require.Equal(
			t,
			[]int{wantFirst, wantTotal, wantTotal},
			[]int{first, total, used},
		)
	}

	checkQuota(defaultVersions, defaultVersions+1)

	_, err = pool.Exec(
		ctx,
		"update dashboard_versions set created_at = now() - interval '91 days' where run_id = $1",
		runs[1],
	)
	require.NoError(t, err)

	orphan := stored("first", uuid.New())
	require.NoError(t, os.WriteFile(orphan, []byte("crash leftover"), 0o600))
	require.NoError(t, store.CleanupDashboards(ctx))
	require.NoFileExists(t, stored("first", runs[1]))
	require.NoFileExists(t, orphan)
	checkQuota(defaultVersions-1, defaultVersions)

	_, err = pool.Exec(
		ctx,
		"update reports set dsl = $2 where id = $1",
		reportID,
		`{"schema_version":2,"name":"history","history":{"max_versions":5}}`,
	)
	require.NoError(t, err)
	require.NoError(t, store.CleanupDashboards(ctx))
	require.FileExists(t, stored("first", latest))
	require.FileExists(t, stored("second", other))
	checkQuota(5, 6)

	_, err = pool.Exec(
		ctx,
		"update reports set dsl = $2 where id = $1",
		reportID,
		`{"schema_version":2,"name":"history","history":{"max_versions":1}}`,
	)
	require.NoError(t, err)
	require.NoError(t, store.CleanupDashboards(ctx))
	require.NoError(t, publish("first", latest, "replay"))

	data, err := os.ReadFile(stored("first", latest))
	require.NoError(t, err)
	require.Equal(t, "c", string(data))
	checkQuota(1, 2)
}
