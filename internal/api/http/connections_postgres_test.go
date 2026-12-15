package http

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresLKCreatesFirstConnection(t *testing.T) {
	t.Parallel()

	const (
		path  = "/connections"
		token = "connection-integration-token"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	q := sqlcgen.New(pool)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	source, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	status, err := source.Status(ctx)
	require.NoError(t, err)
	require.Equal(
		t,
		connection.Status{Source: connection.DBMode, Count: 0},
		status,
	)

	_, err = source.Get(ctx, connection.Grafana, "ops")
	require.ErrorIs(t, err, connection.ErrNotFound)

	logger := slog.New(slog.DiscardHandler)
	router := httplib.NewRouter()
	svc := connection.NewService(source, pool, deps.NewConnectionUsageFinder)
	registerConnectionRoutes(
		authmw.NewPermRouter(router),
		handlers.NewConnectionsHandler(
			svc, auth.NewConnectionCheckLimiter(), 1<<20, logger,
		),
	)

	adminID := uuid.New()

	_, err = pool.Exec(ctx, `
  insert into accounts (id, login, display_name, source, role, password_hash)
  values ($1, 'connectionadmin', 'Admin', 'local', 'admin', 'unused')
 `, adminID)
	require.NoError(t, err)

	admin := sharedEntityFixture{
		pool: pool,
		mux:  router.Mux(),
		actor: auth.Principal{
			AccountID: adminID,
			Login:     "connectionadmin",
			Role:      auth.RoleAdmin,
			Method:    audit.MethodToken,
		},
	}
	empty := admin.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.JSONEq(t, `{"items":[],"total":0}`, empty.Body.String())

	body := `{"name":"ops","kind":"grafana","properties":{"url":"https://grafana.example"},"secrets":{"token":"` + token + `"}}`
	created := admin.call(
		t,
		http.MethodPost,
		path,
		body,
		"",
		http.StatusCreated,
	)
	require.NotEmpty(t, created.Header().Get("ETag"))
	require.NotContains(t, created.Body.String(), token)

	var detail struct {
		ID       uuid.UUID       `json:"id"`
		Source   connection.Mode `json:"source"`
		Revision int64           `json:"revision"`
		Secrets  map[string]bool `json:"secrets"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &detail))
	require.Equal(t, connection.DBMode, detail.Source)
	require.True(t, detail.Secrets["token"])

	stored, err := q.GetConnection(ctx, sqlcgen.GetConnectionParams{
		Kind: string(connection.Grafana),
		Name: "ops",
	})
	require.NoError(t, err)
	require.NotEmpty(t, stored.Secrets)
	require.NotContains(t, string(stored.Secrets), token)
	require.NotContains(t, string(stored.Properties), token)

	_, err = connection.NewProvider(ctx, q, nil)
	require.ErrorIs(t, err, connection.ErrNoSecretsKey)

	entry, err := source.Get(ctx, connection.Grafana, "ops")
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, detail.ID)
	require.Equal(t, detail.ID, uuid.UUID(entry.ID.Bytes))
	require.Positive(t, entry.Revision)
	require.Equal(t, detail.Revision, entry.Revision)
	require.Equal(
		t,
		connection.GrafanaConfig{URL: "https://grafana.example", Token: token},
		entry.Config,
	)

	page := admin.call(
		t,
		http.MethodGet,
		path+"?kind=grafana&q=OPS&limit=1",
		"",
		"",
		http.StatusOK,
	)
	require.NotContains(t, page.Body.String(), token)

	var items httplib.List[struct {
		ID uuid.UUID `json:"id"`
	}]

	require.NoError(t, json.Unmarshal(page.Body.Bytes(), &items))
	require.Equal(t, 1, items.Total)
	require.Len(t, items.Items, 1)
	require.Equal(t, detail.ID, items.Items[0].ID)

	status, err = source.Status(ctx)
	require.NoError(t, err)
	require.Equal(
		t,
		connection.Status{Source: connection.DBMode, Count: 1},
		status,
	)
}
