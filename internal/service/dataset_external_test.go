package service

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func externalTestConfig(t *testing.T) connection.PostgresConfig {
	t.Helper()

	dsn := os.Getenv("PRISM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PRISM_TEST_DATABASE_URL to test against PostgreSQL")
	}

	c, err := pgx.Connect(t.Context(), dsn)
	require.NoError(t, err)

	defer c.Close(t.Context())

	_, err = c.Exec(t.Context(), "create schema if not exists prism_datasets")
	require.NoError(t, err)

	return connection.PostgresConfig{
		DSN:      secret.String(dsn),
		ReadOnly: new(false),
	}
}

func TestPostgresExternalTable(t *testing.T) {
	cfg := externalOption(
		t,
		externalTestConfig(t),
		"default_query_exec_mode",
		"exec",
	)
	ctx := t.Context()
	c, err := pgx.Connect(ctx, cfg.DSN.Value())
	require.NoError(t, err)

	defer c.Close(ctx)

	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	data := &table.Table{Columns: []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: `имя"); --`, Type: table.String},
		{Name: "amount", Type: table.Number},
		{Name: "active", Type: table.Boolean},
		{Name: "day", Type: table.Date},
		{Name: "ts", Type: table.DateTime},
		{Name: "duration", Type: table.Duration},
	}, Rows: [][]any{
		{
			int64(9007199254740993),
			"тест",
			3.25,
			true,
			day,
			day.Add(time.Nanosecond),
			-time.Minute + time.Nanosecond,
		},
		make([]any, 7),
		{int64(2), "", 0.0, false, nil, nil, time.Duration(0)},
	}}

	for range 2 {
		id := uuid.New()
		sum, writeErr := writeExternal(ctx, cfg, id, data)
		require.NoError(t, writeErr)
		t.Cleanup(
			func() { require.NoError(t, dropExternal(context.Background(), cfg, id)) },
		)

		var count int

		require.NoError(
			t,
			c.QueryRow(ctx, `select count(*) from pg_catalog.pg_tables where schemaname='prism_datasets' and tablename=$1`, externalTable(id)[1]).
				Scan(&count),
		)
		require.Equal(t, 1, count)

		got, readErr := readExternal(ctx, cfg, id, data.Columns, sum)
		require.NoError(t, readErr)
		require.Equal(t, data, got)

		if len(data.Rows) > 0 {
			_, err = c.Exec(
				ctx,
				"update "+externalTable(id).Sanitize()+" set id=42",
			)
			require.NoError(t, err)

			_, err = readExternal(ctx, cfg, id, data.Columns, sum)
			require.Error(t, err)
		}

		data.Rows = [][]any{}
	}
}

func TestExternalReadOnly(t *testing.T) {
	for _, flag := range []*bool{nil, new(true)} {
		cfg := connection.PostgresConfig{
			DSN:      "postgresql://unused",
			ReadOnly: flag,
		}
		_, err := writeExternal(t.Context(), cfg, uuid.New(), &table.Table{})
		require.ErrorIs(t, err, connection.ErrNotFound)
	}
}

func TestPostgresExternalWriteDenied(t *testing.T) {
	cfg := externalTestConfig(t)
	ctx := t.Context()
	c, err := pgx.Connect(ctx, cfg.DSN.Value())
	require.NoError(t, err)

	defer c.Close(ctx)

	var allowed bool

	require.NoError(
		t,
		c.QueryRow(ctx, `select exists(select from pg_roles where rolname='pg_read_all_settings' and pg_has_role(oid,'MEMBER') and not has_schema_privilege(oid,'prism_datasets','CREATE'))`).
			Scan(&allowed),
	)

	if !allowed {
		t.Skip("test account cannot assume restricted role")
	}

	cfg = externalOption(t, cfg, "role", "pg_read_all_settings")

	restricted, err := pgx.Connect(ctx, cfg.DSN.Value())
	require.NoError(t, err)

	defer restricted.Close(ctx)

	data := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}

	_, err = writeExternal(ctx, cfg, uuid.New(), data)
	require.Error(t, err)
}

func externalOption(
	t *testing.T,
	cfg connection.PostgresConfig,
	name, value string,
) connection.PostgresConfig {
	t.Helper()

	dsn := cfg.DSN.Value()
	if strings.HasPrefix(dsn, "postgres") {
		u, parseErr := url.Parse(dsn)
		require.NoError(t, parseErr)

		q := u.Query()
		q.Set(name, value)

		u.RawQuery = q.Encode()
		cfg.DSN = secret.String(u.String())
	} else {
		cfg.DSN = secret.String(dsn + " " + name + "=" + value)
	}

	return cfg
}
