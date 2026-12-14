package store

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func postgresReportPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("SBOT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SBOT_TEST_DATABASE_URL to test against PostgreSQL")
	}

	admin, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(admin.Close)

	schema := "report_dsl_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{schema}.Sanitize()

	_, err = admin.Exec(t.Context(), "create schema "+identifier)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, dropErr := admin.Exec(ctx, "drop schema "+identifier+" cascade")
		require.NoError(t, dropErr)
	})

	config, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)

	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.RuntimeParams["application_name"] = schema
	config.MaxConns = 4

	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	files, err := filepath.Glob("../../migrations/init.sql/*.sql")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)

		_, err = pool.Exec(t.Context(), string(raw))
		require.NoError(t, err, file)
	}

	return pool
}

func TestPostgresReportDSLSeparatesNodesAndPreservesJSON(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	other := strings.Replace(
		testReportDSL,
		`"name": "orders"`,
		`"name": "other"`,
		1,
	)
	require.NoError(
		t,
		reports.CreateDSL(t.Context(), []byte(testReportDSL), nil, nil, nil),
	)
	require.NoError(
		t,
		reports.CreateDSL(t.Context(), []byte(other), nil, nil, nil),
	)

	changed := strings.Replace(
		testReportDSL,
		"example.test/data",
		"example.test/new",
		1,
	)
	_, err := pool.Exec(
		t.Context(),
		"update reports set dsl = $2::json where name = $1",
		"orders",
		[]byte(changed),
	)
	require.NoError(t, err)

	report, err := reports.GetByName(t.Context(), "other")
	require.NoError(t, err)
	require.Equal(t, other, string(report.DSL))

	report, err = reports.GetByName(t.Context(), "orders")
	require.NoError(t, err)
	require.Equal(t, changed, string(report.DSL))
}

func TestPostgresSecretDeleteWaitsForArchivedReportReference(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	_, err := pool.Exec(
		ctx,
		"insert into secrets(name, value, host) values ('billing', '', 'example.test')",
	)
	require.NoError(t, err)

	write, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = write.Rollback(ctx) }()

	q := sqlcgen.New(write)

	_, err = q.LockSecretReference(ctx, "billing")
	require.NoError(t, err)

	raw := strings.Replace(
		testReportDSL,
		`"card_uuid":`,
		`"secret": "billing", "card_uuid":`,
		1,
	)
	id, err := q.CreateReportDSL(ctx, sqlcgen.CreateReportDSLParams{
		ID: pgtype.UUID{
			Bytes: uuid.New(),
			Valid: true,
		},
		Name: "orders",
		Dsl:  []byte(raw),
	})
	require.NoError(t, err)

	_, err = write.Exec(
		ctx,
		"update reports set archived = true where id = $1",
		id,
	)
	require.NoError(t, err)

	secrets := NewSecretStore(pool, nil)
	done := make(chan error, 1)

	go func() { done <- secrets.Delete(ctx, "billing") }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
				and wait_event_type = 'Lock' and query like '-- name: LockSecretForDelete%'
		)`).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)

	require.NoError(t, write.Commit(ctx))
	require.ErrorContains(t, <-done, `secret "billing" is used by reports`)
}

func TestPostgresReportLocksConnectionDependenciesWithOnePoolConnection(
	t *testing.T,
) {
	t.Parallel()

	setup := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	cfg := setup.Config()

	cfg.MaxConns = 1

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	q := sqlcgen.New(pool)
	for _, entry := range []struct {
		kind       connection.Kind
		name       string
		properties string
	}{
		{connection.Prometheus, "metrics", `{"grafana":"dash"}`},
		{connection.Grafana, "dash", `{}`},
	} {
		require.NoError(
			t,
			q.InsertConnection(ctx, sqlcgen.InsertConnectionParams{
				ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
				Name:           entry.name,
				Kind:           string(entry.kind),
				Properties:     []byte(entry.properties),
				UpdatedByLogin: "test",
			}),
		)
	}

	source, err := connection.NewProvider(
		ctx,
		nil,
		q,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	require.Equal(t, connection.DBMode, source.Mode())

	raw := strings.Replace(
		testReportDSL,
		`"component": "src.http"`,
		`"component": "src.prometheus", "connection": "metrics"`,
		1,
	)

	raw = strings.Replace(
		raw,
		`"card_uuid": "https://example.test/data"`,
		`"query": "up"`,
		1,
	)

	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	require.NoError(t, reports.CreateDSL(ctx, []byte(raw), nil, nil, source))

	finder := NewConnectionUsageFinder(q, source)
	usages, err := finder.Find(ctx, connection.Grafana, "dash")
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, "orders", usages[0].ReportName)
	require.Equal(t, []string{"orders"}, usages[0].NodeIDs)

	mismatch := strings.Replace(
		raw,
		`"connection": "metrics"`,
		`"connection": "dash"`,
		1,
	)
	require.ErrorIs(
		t,
		reports.CreateDSL(ctx, []byte(mismatch), nil, nil, source),
		connection.ErrKindMismatch,
	)
}
