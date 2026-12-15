package store

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresSavedCheckKeepsConnectionRevision(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx := audit.WithActor(t.Context(), audit.Actor{
		Login: "integration-test", Method: audit.MethodSession,
	})
	q := sqlcgen.New(pool)
	remote := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	t.Cleanup(remote.Close)

	id, err := connection.NewStore(q, nil).Insert(
		ctx, connection.HTTP, "fixture",
		connection.HTTPConfig{BaseURL: remote.URL},
		connection.Actor{Login: "integration-test"},
	)
	require.NoError(t, err)

	source, err := connection.NewProvider(
		ctx,
		nil,
		q,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)

	before, err := q.GetConnectionByID(ctx, id)
	require.NoError(t, err)

	result, err := connection.NewService(source, pool, deps.NewConnectionUsageFinder).
		TestSaved(ctx, uuid.UUID(id.Bytes))
	require.NoError(t, err)
	require.Empty(t, result.Code)

	after, err := q.GetConnectionByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, before, after)

	var resultOfCheck string

	err = pool.QueryRow(ctx, `select result from audit_events where action = 'connection.test' and object_key = $1`,
		uuid.UUID(id.Bytes).String()).
		Scan(&resultOfCheck)
	require.NoError(t, err)
	require.Equal(t, string(audit.ResultSuccess), resultOfCheck)
}
