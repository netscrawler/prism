// Package testpostgres provides an isolated PostgreSQL schema for integration tests.
package testpostgres

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// NewPool creates an isolated schema and applies the project migrations.
func NewPool(t *testing.T, migrations string) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("PRISM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PRISM_TEST_DATABASE_URL to test against PostgreSQL")
	}

	admin, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(admin.Close)

	schema := "prism_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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

	files, err := filepath.Glob(filepath.Join(migrations, "*.sql"))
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
