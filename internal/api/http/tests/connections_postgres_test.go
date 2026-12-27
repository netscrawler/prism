package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func newConnectionFixture(
	t *testing.T,
) (sharedEntityFixture, sharedEntityFixture, *connection.Source) {
	t.Helper()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	q := sqlcgen.New(pool)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	source, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	logger := slog.New(slog.DiscardHandler)
	router := httplib.NewRouter()
	svc := connection.NewService(source, pool, deps.NewConnectionUsageFinder)
	writer := service.NewSecretWriter(pool, cipher)

	svc.Credentials = writer

	routes := common.NewPermRouter(router)
	http2.RegisterSecretRoutes(
		routes,
		handlers.NewSecretsHandler(
			store.NewSecretStore(pool, cipher), writer, 1<<20, logger,
		),
	)
	http2.RegisterConnectionRoutes(
		routes,
		handlers.NewConnectionsHandler(
			svc, auth.NewConnectionCheckLimiter(), 1<<20, logger,
		),
	)

	http2.RegisterReportEditingRoutes(routes, handlers.NewReportsHandler(
		service.NewReportReader(
			pool,
		),
		service.NewReportWriter(pool, logger),
		nil,
		logger,
	), 1<<20)
	routes.Use(handlers.ConnectionContext)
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
	editor := admin

	editor.actor = auth.Principal{
		AccountID: uuid.New(),
		Login:     "source-editor",
		Role:      auth.RoleEditor,
		Method:    audit.MethodSession,
	}
	_, err = pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
	values ($1,'source-editor','Editor','local','editor','unused')`,
		editor.actor.AccountID,
	)
	require.NoError(t, err)

	return admin, editor, source
}

func TestPostgresCreatesFirstConnection(t *testing.T) {
	t.Parallel()

	const (
		path  = "/connections"
		token = "connection-integration-token"
	)

	admin, editor, source := newConnectionFixture(t)
	ctx := t.Context()
	pool, adminID := admin.pool, admin.actor.AccountID
	q := sqlcgen.New(pool)
	status, err := source.Status(ctx)
	require.NoError(t, err)
	require.Equal(
		t,
		connection.Status{Source: connection.DBMode, Count: 0},
		status,
	)

	_, err = source.Get(ctx, connection.Grafana, "ops")
	require.ErrorIs(t, err, connection.ErrNotFound)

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

	viewer := admin

	viewer.actor.Role = auth.RoleViewer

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
		viewer.call(t, op.method, op.route, "", "", http.StatusForbidden)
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

	hidden := editor.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.JSONEq(t, `{"items":[],"total":0}`, hidden.Body.String())
	editor.call(t, http.MethodGet, card, "", "", http.StatusNotFound)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusNotFound)

	etag := created.Header().Get(httplib.HeaderETag)
	editor.call(t, http.MethodPut, card, body, etag, http.StatusNotFound)
	editor.call(t, http.MethodDelete, card, "", etag, http.StatusNotFound)

	const via = `{"name":"prom","kind":"prometheus","properties":{"grafana":"ops","datasource_uid":"data"}}`

	editor.call(
		t,
		http.MethodPost,
		path,
		via,
		"",
		http.StatusUnprocessableEntity,
	)
	editor.call(
		t,
		http.MethodPost,
		path+"/test",
		via,
		"",
		http.StatusUnprocessableEntity,
	)

	_, err = pool.Exec(
		ctx,
		`update source_access set owner_id=$1, everyone_mask=2 where name in ('api','allowed','wrong')`,
		adminID,
	)
	require.NoError(t, err)

	setUse := func(use bool) {
		t.Helper()

		access := card + "/access"
		res := admin.call(t, http.MethodGet, access, "", "", http.StatusOK)
		input := fmt.Sprintf(
			`{"owner_id":"%s","owner":{"view":true,"edit":true,"use":true},
		"groups":{"view":false,"edit":false,"use":false},
		"everyone":{"view":false,"edit":false,"use":%t},"group_ids":[]}`,
			adminID,
			use,
		)
		version := res.Header().Get(httplib.HeaderETag)
		admin.call(
			t,
			http.MethodPut,
			access,
			input,
			version,
			http.StatusNoContent,
		)
		admin.call(
			t,
			http.MethodPut,
			access,
			input,
			version,
			http.StatusConflict,
		)
	}
	setUse(true)
	editor.call(t, http.MethodGet, card+"/access", "", "", http.StatusNotFound)
	editor.call(t, http.MethodGet, card, "", "", http.StatusNotFound)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusNotFound)
	editor.call(t, http.MethodPut, card, body, etag, http.StatusNotFound)

	link := editor.call(t, http.MethodPost, path, via, "", http.StatusCreated)

	var linked struct {
		ID string `json:"id"`
	}

	require.NoError(t, json.Unmarshal(link.Body.Bytes(), &linked))
	setUse(false)

	linkedPath := path + "/" + linked.ID
	resp := editor.call(t, http.MethodGet, linkedPath, "", "", http.StatusOK)
	require.NotContains(t, resp.Body.String(), "ops")
	editor.call(
		t,
		http.MethodPost,
		linkedPath+"/test",
		"",
		"",
		http.StatusForbidden,
	)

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
	require.Contains(t, rec.Body.String(), "connection_schemas")

	var dict struct {
		HTTPSecrets map[string][]string `json:"http_secrets"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dict))
	require.Equal(t, map[string][]string{"api": {"allowed"}}, dict.HTTPSecrets)

	checkConnectionDestination(t, editor, admin)
}

func checkConnectionDestination(
	t *testing.T,
	editor, admin sharedEntityFixture,
) {
	t.Helper()

	const path = "/connections"

	var oldCalls, newCalls atomic.Int32

	server := func(token string, calls *atomic.Int32) *httptest.Server {
		s := httptest.NewServer(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Error("unexpected credentials")
				}

				calls.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}),
		)
		t.Cleanup(s.Close)

		return s
	}
	first, second := server("previous", &oldCalls), server("fresh", &newCalls)
	body := func(url, token string) string {
		var secrets string

		if token != "" {
			secrets = fmt.Sprintf(`,"secrets":{"token":%q}`, token)
		}

		return fmt.Sprintf(
			`{"name":"private","kind":"http","properties":{"base_url":%q,"auth":"bearer"}%s}`,
			url,
			secrets,
		)
	}
	created := editor.call(
		t,
		http.MethodPost,
		path,
		body(first.URL, "previous"),
		"",
		http.StatusCreated,
	)

	var item struct {
		ID      string             `json:"id"`
		Actions auth.ObjectActions `json:"actions"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))
	require.True(t, item.Actions.Manage)

	card := path + "/" + item.ID
	etag := created.Header().Get(httplib.HeaderETag)
	mine := admin.call(
		t,
		http.MethodGet,
		path+"?mine=true&q=private",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[],"total":0}`, mine.Body.String())

	mine = editor.call(
		t,
		http.MethodGet,
		path+"?mine=true&q=private",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, mine.Body.String(), item.ID)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusOK)
	require.EqualValues(t, 1, oldCalls.Load())
	editor.call(
		t,
		http.MethodPut,
		card,
		body(second.URL, ""),
		etag,
		http.StatusUnprocessableEntity,
	)
	editor.call(
		t,
		http.MethodPost,
		path+"/test",
		body(second.URL, ""),
		"",
		http.StatusUnprocessableEntity,
	)
	require.Zero(t, newCalls.Load())
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusOK)
	require.EqualValues(t, 2, oldCalls.Load())

	updated := editor.call(
		t,
		http.MethodPut,
		card,
		body(second.URL, "fresh"),
		etag,
		http.StatusOK,
	)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusOK)
	require.EqualValues(t, 1, newCalls.Load())

	hiddenID := uuid.New()
	_, err := editor.pool.Exec(
		t.Context(),
		`insert into reports(id,name,dsl) values($1,'private-report',
	'{"schema_version":2,"nodes":[{"id":"sensitive","component":"src.http","connection":"private","properties":{"card_uuid":"/api"}}]}')`,
		hiddenID,
	)
	require.NoError(t, err)

	probe := editor.call(t, http.MethodGet, card, "", "", http.StatusOK)
	require.NotContains(t, probe.Body.String(), hiddenID.String())

	blocked := editor.call(
		t,
		http.MethodDelete,
		card,
		"",
		updated.Header().Get(httplib.HeaderETag),
		http.StatusConflict,
	)
	require.NotContains(t, blocked.Body.String(), hiddenID.String())

	_, err = editor.pool.Exec(
		t.Context(),
		`delete from reports where id=$1`,
		hiddenID,
	)
	require.NoError(t, err)
	editor.call(
		t,
		http.MethodDelete,
		card,
		"",
		updated.Header().Get(httplib.HeaderETag),
		http.StatusNoContent,
	)
	admin.call(
		t,
		http.MethodPost,
		path,
		`{"kind":"grafana","name":"private","properties":{"url":"https://other.example"}}`,
		"",
		http.StatusConflict,
	)
}

func TestB02PostgresConnectionRevision(t *testing.T) {
	t.Parallel()

	admin, _, _ := newConnectionFixture(t)

	const (
		path = "/connections"
		body = `{"name":"pg","kind":"postgres","postgres":{"host":"::1","port":5432,"user":"db user","database":"demo","sslmode":"require","password":"private@pw"}}`
	)

	created := admin.call(
		t,
		http.MethodPost,
		path,
		body,
		"",
		http.StatusCreated,
	)

	var item struct {
		ID string `json:"id"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))

	tag := created.Header().Get(httplib.HeaderETag)
	same := admin.call(
		t,
		http.MethodPut,
		path+"/"+item.ID,
		body,
		tag,
		http.StatusOK,
	)
	require.Equal(t, tag, same.Header().Get(httplib.HeaderETag))
	require.Contains(t, same.Body.String(), `"has_password":true`)
	require.NotContains(t, same.Body.String(), "private")
	require.NotContains(t, same.Body.String(), "postgres://")
}
