package tests

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresCreatesFirstConnection(t *testing.T) {
	t.Parallel()

	const (
		path  = "/connections"
		token = "connection-integration-token"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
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
	routes := common.NewPermRouter(router)
	http2.RegisterConnectionRoutes(
		routes,
		handlers.NewConnectionsHandler(
			svc, auth.NewConnectionCheckLimiter(), 1<<20, logger,
		),
	)

	routes.Get(
		"/dictionaries",
		auth.PermEditorContractsRead,
		handlers.NewEditorContractsHandler(q, logger).Dictionaries,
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

	noSources := admin.call(
		t, http.MethodGet, "/dictionaries", "", "", http.StatusOK,
	)
	require.Contains(t, noSources.Body.String(), `"connections":[]`)
	require.Contains(t, noSources.Body.String(), `"http_secrets":{}`)

	body := `{"name":"ops","kind":"grafana","properties":{"url":"https://grafana.example"},"secrets":{"token":"` + token + `"}}`
	created := admin.call(
		t,
		http.MethodPost,
		path,
		body,
		"",
		http.StatusCreated,
	)
	require.NotEmpty(t, created.Header().Get(httplib.HeaderETag))
	require.NotContains(t, created.Body.String(), token)

	dictionaries := admin.call(
		t, http.MethodGet, "/dictionaries", "", "", http.StatusOK,
	)
	validateOpenAPIResponse(t, "GET /api/v1/dictionaries", dictionaries)
	require.Contains(t, dictionaries.Body.String(), "connection_schemas")
	require.NotContains(t, dictionaries.Body.String(), "grafana.example")
	require.NotContains(t, dictionaries.Body.String(), token)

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

	editor := admin

	editor.actor.Role = auth.RoleEditor
	editor.actor.Permissions = auth.EffectivePermissions(
		auth.RoleEditor, []string{"manage_delivery", "publish_reports"},
	)

	card := path + "/" + detail.ID.String()

	for _, op := range []struct{ method, route string }{
		{http.MethodGet, path},
		{http.MethodGet, card},
		{http.MethodPost, path},
		{http.MethodPut, card},
		{http.MethodDelete, card},
		{http.MethodPost, path + "/test"},
		{http.MethodPost, card + "/test"},
	} {
		editor.call(t, op.method, op.route, "", "", http.StatusForbidden)
	}

	_, err = pool.Exec(ctx, `
		insert into connections(id, name, kind, properties, updated_by_login)
		values ($1, 'api', 'http', '{"base_url":"https://service.test:8443/path"}', 'admin')
	`, uuid.New())
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into secrets(id, name, host, value) values
		($1, 'wrong', 'service.test:443', 'secret-value'),
		($2, 'allowed', 'service.test:8443', 'secret-value')
	`, uuid.New(), uuid.New())
	require.NoError(t, err)

	rec := editor.call(
		t,
		http.MethodGet,
		"/dictionaries",
		"",
		"",
		http.StatusOK,
	)
	require.NotContains(t, rec.Body.String(), "service.test")
	require.NotContains(t, rec.Body.String(), "secret-value")
	require.NotContains(t, rec.Body.String(), token)
	require.NotContains(t, rec.Body.String(), "connection_schemas")

	var dict struct {
		HTTPSecrets map[string][]string `json:"http_secrets"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dict))
	require.Equal(t, map[string][]string{"api": {"allowed"}}, dict.HTTPSecrets)
}
