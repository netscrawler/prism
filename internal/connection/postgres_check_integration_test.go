package connection

import (
	"os"
	"testing"

	"prism/internal/pkg/secret"

	"github.com/stretchr/testify/require"
)

func TestPostgresConnectionCheckAgainstDatabase(t *testing.T) {
	t.Parallel()

	dsn := os.Getenv("PRISM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PRISM_TEST_DATABASE_URL to test against PostgreSQL")
	}

	require.NoError(t, Postgres.Test(t.Context(), PostgresConfig{
		DSN: secret.String(dsn),
	}, nil))
}
