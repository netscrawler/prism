package tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/browser"
	"prism/internal/pipeline"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const (
	scriptListPath = "/api/v1/scripts"
	scriptOrigin   = "https://scripts.example"
	scriptInitial  = `{"name":"Library.lua","code":"os.exit(42)","comment":"first note"}`
	scriptUpdated  = `{"name":"Library.lua","code":"return 2"}`
	scriptBroken   = `{"name":"Library.lua","code":"\n\n\n\n\n\nfunction unfinished()"}`
)

func TestPostgresScriptVersions(t *testing.T) {
	t.Parallel()

	fixture := newScriptHTTPFixture(t)
	_, admin := fixture.account(t, auth.RoleAdmin)
	_, editor := fixture.account(t, auth.RoleEditor)
	_, viewer := fixture.account(t, auth.RoleViewer)

	fixture.call(
		t,
		"",
		http.MethodGet,
		scriptListPath,
		"",
		"",
		http.StatusUnauthorized,
	)
	fixture.call(
		t,
		viewer,
		http.MethodGet,
		scriptListPath,
		"",
		"",
		http.StatusForbidden,
	)
	fixture.call(
		t,
		viewer,
		http.MethodPost,
		scriptListPath,
		scriptInitial,
		"",
		http.StatusForbidden,
	)

	broken := fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		scriptBroken,
		"",
		http.StatusUnprocessableEntity,
	)
	requireScriptCompilationError(t, broken)

	empty := fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		`{"name":"Library.lua","code":"--[[ draft ]]"}`,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, empty.Body.String(), `"path":"/code"`)
	require.Contains(t, empty.Body.String(), `"code":"empty_code"`)

	created := fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		scriptInitial,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	require.True(t, strings.HasPrefix(path, scriptListPath+"/"))

	id, err := uuid.Parse(strings.TrimPrefix(path, scriptListPath+"/"))
	require.NoError(t, err)

	tag := created.Header().Get(httplib.HeaderETag)
	require.Equal(t, httplib.ETag("script", id.String(), 1), tag)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"id":%q,"name":"Library.lua","revision":1,"code":"os.exit(42)","comment":"first note","actions":{"view":true,"edit":true,"use":true,"manage":true}}`,
			id,
		),
		created.Body.String(),
	)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update script_access set everyone_mask=1",
	)
	require.NoError(t, err)

	detail := fixture.call(
		t,
		editor,
		http.MethodGet,
		path,
		"",
		"",
		http.StatusOK,
	)
	require.Equal(t, tag, detail.Header().Get(httplib.HeaderETag))
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"id":%q,"name":"Library.lua","revision":1,"code":"os.exit(42)","comment":"first note","usage":[],"actions":{"view":true,"edit":false,"use":false,"manage":false}}`,
			id,
		),
		detail.Body.String(),
	)

	list := fixture.call(
		t,
		editor,
		http.MethodGet,
		scriptListPath+"?q=LIB&limit=1&offset=0",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"id":%q,"name":"Library.lua","revision":1,"usage":[],"actions":{"view":true,"edit":false,"use":false,"manage":false}}],"total":1}`,
			id,
		),
		list.Body.String(),
	)
	fixture.call(
		t,
		viewer,
		http.MethodGet,
		path+"/versions/1",
		"",
		"",
		http.StatusForbidden,
	)
	fixture.call(
		t,
		editor,
		http.MethodPut,
		path,
		scriptUpdated,
		tag,
		http.StatusForbidden,
	)
	fixture.call(
		t,
		editor,
		http.MethodDelete,
		path,
		"",
		tag,
		http.StatusForbidden,
	)
	fixture.call(
		t,
		editor,
		http.MethodPost,
		path+"/rollback",
		`{"version":1}`,
		tag,
		http.StatusForbidden,
	)

	for _, spec := range []struct{ method, suffix, body string }{
		{http.MethodPut, "", scriptUpdated},
		{http.MethodDelete, "", ""},
		{http.MethodPost, "/rollback", `{"version":1}`},
	} {
		fixture.call(
			t,
			admin,
			spec.method,
			path+spec.suffix,
			spec.body,
			"",
			http.StatusPreconditionRequired,
		)
		fixture.call(
			t,
			admin,
			spec.method,
			path+spec.suffix,
			spec.body,
			"W/"+tag,
			http.StatusBadRequest,
		)
	}

	broken = fixture.call(
		t,
		admin,
		http.MethodPut,
		path,
		scriptBroken,
		tag,
		http.StatusUnprocessableEntity,
	)
	requireScriptCompilationError(t, broken)

	updated := fixture.call(
		t,
		admin,
		http.MethodPut,
		path,
		scriptUpdated,
		tag,
		http.StatusOK,
	)
	tag2 := updated.Header().Get(httplib.HeaderETag)
	require.Equal(t, httplib.ETag("script", id.String(), 2), tag2)

	repeated := fixture.call(
		t,
		admin,
		http.MethodPut,
		path,
		scriptUpdated,
		tag2,
		http.StatusOK,
	)
	require.Equal(t, tag2, repeated.Header().Get(httplib.HeaderETag))
	require.JSONEq(t, updated.Body.String(), repeated.Body.String())

	stale := fixture.call(
		t,
		admin,
		http.MethodPut,
		path,
		scriptUpdated,
		tag,
		http.StatusConflict,
	)
	require.Contains(t, stale.Body.String(), `"error":"version_conflict"`)
	require.Equal(t, tag2, stale.Header().Get(httplib.HeaderETag))

	versions := fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/versions?limit=1&offset=1",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, versions.Body.String(), `"total":2`)
	require.Contains(t, versions.Body.String(), `"version":1`)
	require.Contains(t, versions.Body.String(), `"comment":"first note"`)
	require.NotContains(t, versions.Body.String(), `"code"`)

	version := fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/versions/1",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, version.Body.String(), `"code":"os.exit(42)"`)
	require.Contains(t, version.Body.String(), `"rollback_from":null`)
	fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/versions/3",
		"",
		"",
		http.StatusNotFound,
	)
	fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/versions?q=",
		"",
		"",
		http.StatusBadRequest,
	)
	fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/diff?from=1&from=2&to=2",
		"",
		"",
		http.StatusBadRequest,
	)

	diff := fixture.call(
		t,
		editor,
		http.MethodGet,
		path+"/diff?from=1&to=2",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(
		t,
		`{"changes":[{"path":"/code","old_present":true,"new_present":true,
		"old_value":"os.exit(42)","new_value":"return 2"}]}`,
		diff.Body.String(),
	)

	rolledBack := fixture.call(
		t,
		admin,
		http.MethodPost,
		path+"/rollback",
		`{"version":1,"comment":"restore"}`,
		tag2,
		http.StatusOK,
	)
	tag3 := rolledBack.Header().Get(httplib.HeaderETag)
	require.Equal(t, httplib.ETag("script", id.String(), 3), tag3)
	require.Contains(t, rolledBack.Body.String(), `"code":"os.exit(42)"`)

	for _, suffix := range []string{"/versions?limit=1", "/versions/3"} {
		history := fixture.call(
			t,
			editor,
			http.MethodGet,
			path+suffix,
			"",
			"",
			http.StatusOK,
		)
		require.Contains(t, history.Body.String(), `"rollback_from":1`)
		require.Contains(t, history.Body.String(), `"comment":"restore"`)
	}

	_, err = fixture.pool.Exec(t.Context(), `
		update script_versions set code = $1 where version = 1
	`, strings.Repeat("\n", 6)+"function unfinished()")
	require.NoError(t, err)

	broken = fixture.call(
		t,
		admin,
		http.MethodPost,
		path+"/rollback",
		`{"version":1}`,
		tag3,
		http.StatusUnprocessableEntity,
	)
	requireScriptCompilationError(t, broken)
	require.Equal(
		t,
		tag3,
		fixture.call(t, editor, http.MethodGet, path, "", "", http.StatusOK).
			Header().
			Get(httplib.HeaderETag),
	)
	fixture.call(
		t,
		admin,
		http.MethodDelete,
		path,
		"",
		tag3,
		http.StatusNoContent,
	)
	fixture.call(t, editor, http.MethodGet, path, "", "", http.StatusNotFound)

	reserved := fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		`{"name":"library.lua","code":"return 1"}`,
		"",
		http.StatusConflict,
	)
	require.Contains(
		t,
		reserved.Body.String(),
		`"error":"script_name_conflict"`,
	)

	var (
		denied   []string
		redacted bool
	)

	err = fixture.pool.QueryRow(t.Context(), `
		select array_agg(action order by id), bool_and(object_key = '' and details = '{}'::jsonb)
		from audit_events where object_type = 'script' and method = 'token' and result = 'denied'
	`).Scan(&denied, &redacted)
	require.NoError(t, err)
	require.Equal(t, []string{
		"script.read",
		"script.create",
		"script.read",
		"script.update",
		"script.delete",
		"script.rollback",
	}, denied)
	require.True(t, redacted)
}

func TestPostgresScriptValidationAndDependencies(t *testing.T) {
	t.Parallel()

	fixture := newScriptHTTPFixture(t)
	adminID, admin := fixture.account(t, auth.RoleAdmin)
	otherAdminID, _ := fixture.account(t, auth.RoleAdmin)

	for _, body := range []string{`{"name":"Library.lua"}`, `{"name":"Library.lua","code":null}`} {
		missing := fixture.call(
			t,
			admin,
			http.MethodPost,
			scriptListPath,
			body,
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, missing.Body.String(), `"path":"/code"`)
	}

	for _, body := range []string{
		`{"name":"Library.lua","code":"","unknown":"private body"}`,
		`{"name":"Library.lua","code":"private body","code":""}`,
		`{"name":"Library.lua","code":["private body"]}`,
		`{"name":"Library.lua","code":""}{"code":"private body"}`,
	} {
		bad := fixture.call(
			t,
			admin,
			http.MethodPost,
			scriptListPath,
			body,
			"",
			http.StatusBadRequest,
		)
		require.NotContains(t, bad.Body.String(), "private body")
	}

	oversize := `{"name":"Library.lua","code":"` + strings.Repeat(
		"x",
		4096,
	) + `"}`
	fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		oversize,
		"",
		http.StatusRequestEntityTooLarge,
	)

	created := fixture.call(
		t,
		admin,
		http.MethodPost,
		scriptListPath,
		scriptUpdated,
		"",
		http.StatusCreated,
	)
	require.Contains(t, created.Body.String(), `"code":"return 2"`)

	report, run := uuid.New(), uuid.New()
	_, err := fixture.pool.Exec(t.Context(), `
		insert into reports (id, name, dsl, archived) values ($1, 'archive',
			'{"nodes":[{"component":"xf.lua","properties":{"script_name":"Library.lua"}}]}', true)
	`, report)
	require.NoError(t, err)

	foreignRun := uuid.New()

	_, err = fixture.pool.Exec(t.Context(), `
		insert into runs (id, kind, state, author_id, snapshot) values
		($1, 'preview', 'queued', $2, '{"scripts":{"Library.lua":""}}'),
		($3, 'preview', 'queued', $4, '{"scripts":{"Library.lua":""}}')
	`, run, adminID, foreignRun, otherAdminID)
	require.NoError(t, err)

	path, tag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)
	detail := fixture.call(
		t,
		admin,
		http.MethodGet,
		path,
		"",
		"",
		http.StatusOK,
	)
	require.Contains(
		t,
		detail.Body.String(),
		fmt.Sprintf(`"report_id":%q`, report),
	)
	require.Contains(t, detail.Body.String(), `"archived":true`)

	inUse := fixture.call(
		t,
		admin,
		http.MethodDelete,
		path,
		"",
		tag,
		http.StatusConflict,
	)

	var failure httplib.HTTPError

	require.NoError(t, json.Unmarshal(inUse.Body.Bytes(), &failure))
	require.Equal(t, "resource_in_use", failure.Kind)
	require.ElementsMatch(t, []httplib.Dependency{
		{Type: "report", ID: report}, {Type: "run", ID: run},
	}, failure.Dependencies)
	require.NotContains(t, inUse.Body.String(), foreignRun.String())

	_, err = fixture.pool.Exec(
		t.Context(),
		"delete from reports where id = $1",
		report,
	)
	require.NoError(t, err)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update runs set state = 'failed' where id = $1",
		run,
	)
	require.NoError(t, err)

	hidden := fixture.call(
		t,
		admin,
		http.MethodDelete,
		path,
		"",
		tag,
		http.StatusConflict,
	)
	require.Contains(t, hidden.Body.String(), `"error":"resource_in_use"`)
	require.NotContains(t, hidden.Body.String(), foreignRun.String())

	var (
		conflicts int
		redacted  bool
	)

	err = fixture.pool.QueryRow(t.Context(), `
		select count(*), bool_and(object_key = '' and details = '{}'::jsonb) from audit_events
		where object_type = 'script' and action = 'script.delete' and result = 'conflict' and actor_id = $1
	`, adminID).Scan(&conflicts, &redacted)
	require.NoError(t, err)
	require.Equal(t, 2, conflicts)
	require.True(t, redacted)
}

func TestPostgresScriptSessionCSRF(t *testing.T) {
	t.Parallel()

	fixture := newScriptHTTPFixture(t)
	id, _ := fixture.account(t, auth.RoleAdmin)
	session, csrf, err := fixture.sessions.Create(
		t.Context(), auth.Account{ID: id}, "", netip.Addr{}, "",
	)
	require.NoError(t, err)

	for _, tc := range []struct {
		origin string
		token  string
		status int
	}{
		{scriptOrigin, "", http.StatusForbidden},
		{"https://other.example", csrf, http.StatusForbidden},
		{scriptOrigin, csrf, http.StatusCreated},
	} {
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			scriptListPath,
			strings.NewReader(scriptInitial),
		)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
		req.Header.Set(httplib.ContentType, "application/json")
		req.Header.Set(httplib.Origin, tc.origin)
		req.Header.Set(httplib.XCSRFToken, tc.token)

		rec := httptest.NewRecorder()
		fixture.mux.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code, rec.Body.String())
	}
}

type scriptHTTPFixture struct {
	datasets      *service.DatasetManager
	dashboards    *service.DashboardManager
	csrfBySession map[string]string
	pool          *pgxpool.Pool
	sessions      *auth.Sessions
	mux           http.Handler
}

func newScriptHTTPFixture(t *testing.T) scriptHTTPFixture {
	t.Helper()

	return newScriptHTTPFixtureWithSources(
		t,
		1024,
		map[string]collector.SourceFetcher{
			"src.postgres": previewSource{value: "second", extra: "third"},
		},
	)
}

func newScriptHTTPFixtureWithSources(
	t *testing.T,
	maxBody int64,
	fetchers map[string]collector.SourceFetcher,
) scriptHTTPFixture {
	t.Helper()

	pool := testpostgres.NewPool(t, testMigrations)
	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.Groups = handlers.NewGroupsHandler(auth.NewGroups(pool), maxBody, log)

	sources, err := connection.NewProvider(t.Context(), sqlcgen.New(pool), nil)
	require.NoError(t, err)

	runner, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), Log: log},
		fetchers,
	)
	require.NoError(t, err)

	deps.Reports = handlers.NewReportsHandler(
		service.NewReportReader(pool),
		service.NewReportWriter(pool, log),
		nil,
		log,
	)

	datasets := service.NewDatasetManager(
		pool,
		log,
		runner,
		store.RunSnapshots{Connections: sources, Location: time.UTC},
		time.Minute,
		t.TempDir(),
	)
	chromium, browserErr := browser.NewPool(
		os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"),
		1,
	)
	require.NoError(t, browserErr)
	t.Cleanup(chromium.Close)

	dashboards := service.NewDashboardManager(pool, log, datasets, chromium)

	deps.Dashboards = handlers.NewDashboardsHandler(dashboards, log)
	deps.Datasets = handlers.NewDatasetsHandler(datasets, log)
	deps.Scripts = handlers.NewScriptsHandler(
		service.NewScriptManager(pool, log),
		maxBody,
		log,
	)

	server := http2.New(
		&http2.Config{MaxBodyBytes: maxBody},
		&web.Config{Enabled: true, PublicOrigin: scriptOrigin},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	)

	return scriptHTTPFixture{
		datasets:   datasets,
		dashboards: dashboards,
		pool:       pool,
		sessions:   deps.Sessions,
		mux:        server.Router().Mux(),
	}
}

func (f scriptHTTPFixture) account(
	t *testing.T,
	role string,
) (uuid.UUID, string) {
	t.Helper()

	id := uuid.New()
	login := id.String()
	_, err := f.pool.Exec(t.Context(), `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, $2, $2, 'local', $3, 'unused')
	`, id, login, role)
	require.NoError(t, err)

	if f.csrfBySession != nil {
		session, csrf, sessionErr := f.sessions.Create(
			t.Context(),
			auth.Account{ID: id},
			"",
			netip.Addr{},
			"",
		)
		require.NoError(t, sessionErr)

		f.csrfBySession[session] = csrf

		return id, session
	}

	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: id, Login: login, Method: audit.MethodSession},
	)
	token, err := f.sessions.CreateToken(ctx, id, "script-http-test", 1)
	require.NoError(t, err)

	return id, token.Token
}

func (f scriptHTTPFixture) call(
	t *testing.T, token, method, path, body, etag string, status int,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		t.Context(),
		method,
		path,
		strings.NewReader(body),
	)
	req.Header.Set(httplib.ContentType, "application/json")

	if csrf, ok := f.csrfBySession[token]; ok {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		req.Header.Set(httplib.Origin, scriptOrigin)
		req.Header.Set(httplib.XCSRFToken, csrf)
	} else if token != "" {
		req.Header.Set(httplib.Authorization, "Bearer "+token)
	}

	if etag != "" {
		req.Header.Set(httplib.IfMatch, etag)
	}

	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	require.Equal(
		t,
		status,
		rec.Code,
		"%s %s: %s",
		method,
		path,
		rec.Body.String(),
	)

	return rec
}

func requireScriptCompilationError(
	t *testing.T,
	rec *httptest.ResponseRecorder,
) {
	t.Helper()

	require.Contains(t, rec.Body.String(), `"error":"validation_failed"`)
	require.Contains(t, rec.Body.String(), `"path":"/code"`)
	require.Contains(t, rec.Body.String(), `"code":"lua_compile"`)
	require.Contains(t, rec.Body.String(), "Строка 7:")
	require.Contains(t, rec.Body.String(), "EOF")
}

func TestPostgresScriptAccess(t *testing.T) {
	t.Parallel()
	t.Run("token", func(t *testing.T) {
		t.Parallel()
		checkScriptAccess(t, newScriptHTTPFixture(t))
	})
	t.Run("session", func(t *testing.T) {
		t.Parallel()

		f := newScriptHTTPFixture(t)

		f.csrfBySession = make(map[string]string)
		checkScriptAccess(t, f)
	})
}

func checkScriptAccess(t *testing.T, f scriptHTTPFixture) {
	t.Helper()

	owner, token := f.account(t, auth.RoleEditor)
	member, other := f.account(t, auth.RoleEditor)
	second, secondToken := f.account(t, auth.RoleAdmin)
	_, outsider := f.account(t, auth.RoleEditor)
	viewer, viewerToken := f.account(t, auth.RoleViewer)
	created := f.call(
		t,
		token,
		http.MethodPost,
		scriptListPath,
		scriptInitial,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	access := path + "/access"
	read := func(who string) *httptest.ResponseRecorder {
		return f.call(t, who, http.MethodGet, access, "", "", http.StatusOK)
	}
	require.Contains(t, read(token).Body.String(), `"available_groups":[]`)

	group := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		"insert into access_groups (id,name,name_norm) values ($1,'Test','test')",
		group,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"insert into account_groups values ($1,$2)",
		member,
		group,
	)
	require.NoError(t, err)

	initial := read(token)
	aclTag := initial.Header().Get(httplib.HeaderETag)
	require.Equal(
		t,
		httplib.ETag(
			"script_access",
			strings.TrimPrefix(path, scriptListPath+"/"),
			1,
		),
		aclTag,
	)
	require.NotContains(t, initial.Body.String(), viewer.String())
	require.Contains(t, initial.Body.String(), group.String())
	require.Contains(t, initial.Body.String(), second.String())
	require.Contains(t, initial.Body.String(), `"group_ids":[]`)
	f.call(t, viewerToken, http.MethodGet, access, "", "", http.StatusForbidden)

	require.Equal(t, aclTag, read(secondToken).Header().Get(httplib.HeaderETag))

	for _, who := range []string{other, outsider} {
		for _, suffix := range []string{"", "/access", "/versions", "/versions/1", "/diff?from=1&to=1"} {
			hidden := f.call(
				t,
				who,
				http.MethodGet,
				path+suffix,
				"",
				"",
				http.StatusNotFound,
			)
			missing := f.call(
				t,
				who,
				http.MethodGet,
				scriptListPath+"/"+uuid.NewString()+suffix,
				"",
				"",
				http.StatusNotFound,
			)
			require.Empty(t, hidden.Header().Get(httplib.HeaderETag))

			var missingErr, hiddenErr httplib.HTTPError

			require.NoError(
				t,
				json.Unmarshal(missing.Body.Bytes(), &missingErr),
			)
			require.NoError(t, json.Unmarshal(hidden.Body.Bytes(), &hiddenErr))

			missingErr.RequestID = ""
			hiddenErr.RequestID = ""
			require.Equal(t, missingErr, hiddenErr)
		}

		list := f.call(
			t,
			who,
			http.MethodGet,
			scriptListPath+"?q=Library",
			"",
			"",
			http.StatusOK,
		)
		require.JSONEq(t, `{"items":[],"total":0}`, list.Body.String())
	}

	input := func(id uuid.UUID, groups string) string {
		return fmt.Sprintf(
			`{"owner_id":%q,
 "owner":{"view":true,"use":true,"edit":true},
 "groups":{"view":true,"use":false,"edit":true},
 "everyone":{"view":false,"use":true,"edit":false},
 "group_ids":[%s]}`,
			id,
			groups,
		)
	}
	body := input(owner, fmt.Sprintf("%q", group))
	put := func(who, body, revision string, status int) *httptest.ResponseRecorder {
		return f.call(t, who, http.MethodPut, access, body, revision, status)
	}
	put(token, body, "", http.StatusPreconditionRequired)
	put(token, body, tag, http.StatusBadRequest)

	for _, invalid := range []string{
		input(viewer, ""),
		input(owner, fmt.Sprintf("%q,%q", group, group)),
		input(owner, fmt.Sprintf("%q", uuid.New())),
		strings.Replace(body, `"view":true`, `"view":false`, 1),
		strings.Replace(body, `"edit":true`, `"edit":false`, 1),
		strings.Replace(body, `"use":true,`, "", 1),
		strings.Replace(input(owner, ""), `"group_ids":[]`, `"group_ids":null`, 1),
	} {
		put(token, invalid, aclTag, http.StatusUnprocessableEntity)
	}

	put(token, body, aclTag, http.StatusNoContent)

	next := read(token).Header().Get(httplib.HeaderETag)
	require.NotEqual(t, aclTag, next)

	stale := put(token, body, aclTag, http.StatusConflict)
	require.Equal(t, next, stale.Header().Get(httplib.HeaderETag))
	put(other, body, next, http.StatusForbidden)
	f.call(t, other, http.MethodDelete, path, "", tag, http.StatusForbidden)

	updated := f.call(
		t,
		other,
		http.MethodPut,
		path,
		scriptUpdated,
		tag,
		http.StatusOK,
	)
	require.Contains(t, updated.Body.String(), `"manage":false`)

	secondTag := updated.Header().Get(httplib.HeaderETag)

	put(secondToken, input(second, ""), next, http.StatusNoContent)

	lost := put(token, body, next, http.StatusNotFound)
	require.Empty(t, lost.Header().Get(httplib.HeaderETag))

	lost = f.call(
		t,
		other,
		http.MethodPut,
		path,
		scriptUpdated,
		tag,
		http.StatusNotFound,
	)
	require.Empty(t, lost.Header().Get(httplib.HeaderETag))
	f.call(
		t,
		other,
		http.MethodPost,
		path+"/rollback",
		`{"version":1}`,
		secondTag,
		http.StatusNotFound,
	)
	f.call(
		t,
		other,
		http.MethodDelete,
		path,
		"",
		secondTag,
		http.StatusNotFound,
	)

	transferred := read(secondToken)
	require.Contains(
		t,
		transferred.Body.String(),
		fmt.Sprintf(`"creator_id":%q`, owner),
	)
	require.Contains(
		t,
		transferred.Body.String(),
		fmt.Sprintf(`"owner_id":%q`, second),
	)

	var count int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from script_versions").
			Scan(&count),
	)
	require.Equal(t, 2, count)

	err = f.pool.QueryRow(t.Context(), `
 select count(*) from audit_events where action='script.access' and result='success'
 and actor_id=$1 and details->>'owner_id'=$2`, second, second.String()).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	f.call(
		t,
		secondToken,
		http.MethodDelete,
		path,
		"",
		secondTag,
		http.StatusNoContent,
	)
}
