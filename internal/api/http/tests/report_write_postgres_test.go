package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	reportWritePath = "/reports"
	reportWriteBody = `{"dsl":{
	"schema_version":2,"name":"Sales","title":"Sales","evaluation":"true",
	"x-ui":{"note":"\u0000","number":1e200000},
	"nodes":[
		{"id":"data","component":"src.http","properties":{"card_uuid":"https://example.test/data"}},
		{"id":"output","component":"snk.report","inputs":["data"],"properties":{
			"title":"Sales","formats":["csv"],"layout":{"page":{"orientation":"portrait"},
			"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"data"}]}]}}}
	]},"comment":"first note"}`
)

func TestPostgresReportRejectsSystemCron(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	makeRuleAdmin(t, &f)

	body := strings.Replace(
		reportWriteBody,
		`"nodes":[`,
		`"crons":["Очистка сообщений"],"nodes":[`,
		1,
	)
	for _, path := range []string{reportWritePath, reportWritePath + "/validate"} {
		response := f.call(
			t,
			http.MethodPost,
			path,
			body,
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, response.Body.String(), `"path":"/crons/0"`)
		require.Contains(t, response.Body.String(), `"code":"cron_not_found"`)
	}
}

func TestPostgresReportWrite(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	_, err := f.pool.Exec(t.Context(), `
		insert into crons (name, cron, public_id) values ('daily', '0 9 * * *', $1)
	`, uuid.New())
	require.NoError(t, err)

	_, err = f.pool.Exec(t.Context(), `
		insert into recipients (name, type, remote_path, public_id) values ('outbox', 'smb', 'reports', $1)
	`, uuid.New())
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=$1 where resource in ('recipient','cron')",
		f.actor.AccountID,
	)
	require.NoError(t, err)

	withLinks := strings.Replace(
		reportWriteBody,
		`"nodes":[`,
		`"recipients":["outbox"],"crons":["daily"],"nodes":[`,
		1,
	)
	for _, path := range []string{reportWritePath, reportWritePath + "/validate"} {
		v1 := strings.Replace(
			reportWriteBody,
			`"schema_version":2`,
			`"schema_version":1`,
			1,
		)
		bad := f.call(
			t,
			http.MethodPost,
			path,
			v1,
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, bad.Body.String(), `"path":"/schema_version"`)
	}

	badNode := strings.Replace(
		reportWriteBody,
		`"card_uuid":`,
		`"typo":1,"card_uuid":`,
		1,
	)
	bad := f.call(
		t,
		http.MethodPost,
		reportWritePath+"/validate",
		badNode,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, bad.Body.String(), `"path":"/nodes/0/properties/typo"`)

	active := strings.Replace(
		reportWriteBody,
		`"name":"Sales"`,
		`"name":"Sales","active":true`,
		1,
	)

	active = strings.Replace(active, "first note", strings.Repeat("я", 1001), 1)

	bad = f.call(
		t,
		http.MethodPost,
		reportWritePath,
		active,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(
		t,
		bad.Body.String(),
		`"code":"initially_inactive_required"`,
	)
	validateOpenAPIResponse(t, "POST /api/v1/reports", bad)

	var failure struct {
		Fields []struct {
			Path string `json:"path"`
			Code string `json:"code"`
		} `json:"fields"`
	}

	require.NoError(t, json.Unmarshal(bad.Body.Bytes(), &failure))
	require.Len(t, failure.Fields, 2)
	require.Equal(t, "/active", failure.Fields[0].Path)
	require.Equal(t, "/comment", failure.Fields[1].Path)
	require.Equal(t, "invalid_comment", failure.Fields[1].Code)

	ok := f.call(
		t,
		http.MethodPost,
		reportWritePath+"/validate",
		strings.Replace(
			reportWriteBody,
			"first note",
			strings.Repeat("я", 1000),
			1,
		),
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"valid":true,"fields":[]}`, ok.Body.String())
	validateOpenAPIResponse(t, "POST /api/v1/reports/validate", ok)

	created := f.call(
		t,
		http.MethodPost,
		reportWritePath,
		withLinks,
		"",
		http.StatusCreated,
	)
	validateOpenAPIResponse(t, "POST /api/v1/reports", created)

	path, etag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)
	require.True(t, strings.HasPrefix(path, reportWritePath+"/"))
	require.NotEmpty(t, etag)
	require.Contains(t, created.Body.String(), `"version":1`)
	require.Contains(
		t,
		created.Body.String(),
		`"x-ui":{"note":"\u0000","number":1e200000}`,
	)
	f.call(
		t,
		http.MethodPost,
		path+"/validate",
		reportWriteBody,
		"",
		http.StatusOK,
	)

	f.call(
		t,
		http.MethodPost,
		reportWritePath,
		strings.Replace(reportWriteBody, `"name":"Sales"`, `"name":"sales"`, 1),
		"",
		http.StatusConflict,
	)
	f.call(
		t,
		http.MethodPut,
		path,
		reportWriteBody,
		"",
		http.StatusPreconditionRequired,
	)

	updated := f.call(t, http.MethodPut, path, withLinks, etag, http.StatusOK)
	require.Contains(t, updated.Body.String(), `"version":2`)

	conflict := f.call(
		t,
		http.MethodPut,
		path,
		reportWriteBody,
		etag,
		http.StatusConflict,
	)

	var conflictBody httplib.HTTPError

	require.NoError(t, json.Unmarshal(conflict.Body.Bytes(), &conflictBody))
	require.Equal(t, "version_conflict", conflictBody.Kind)
	require.Equal(
		t,
		updated.Header().Get(httplib.HeaderETag),
		conflictBody.ETag,
	)

	var recipients, crons int

	reportID := strings.TrimPrefix(path, reportWritePath+"/")
	readLinks := func() {
		t.Helper()
		require.NoError(t, f.pool.QueryRow(t.Context(), `
			select (select count(*) from report_recipients where report_id=$1),
			       (select count(*) from report_crons where report_id=$1)
		`, reportID).Scan(&recipients, &crons))
	}
	readLinks()
	require.Equal(t, 1, recipients)
	require.Equal(t, 1, crons)

	cleared := f.call(
		t,
		http.MethodPut,
		path,
		reportWriteBody,
		updated.Header().Get(httplib.HeaderETag),
		http.StatusOK,
	)
	require.Contains(t, cleared.Body.String(), `"version":3`)
	readLinks()
	require.Zero(t, recipients)
	require.Zero(t, crons)

	viewer := f

	viewer.actor.Role = auth.RoleViewer
	viewer.call(
		t,
		http.MethodPut,
		path,
		reportWriteBody,
		etag,
		http.StatusNotFound,
	)

	var (
		versions, auditCount, conflicts int
		raw                             string
	)

	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select count(*), max(dsl::text) from report_versions where report_id = $1
	`, reportID).Scan(&versions, &raw))
	require.Equal(t, 3, versions)
	require.Contains(t, raw, `"x-ui":{"note":"\u0000","number":1e200000}`)
	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select count(*) filter (where result='success'), count(*) filter (where result='conflict')
		from audit_events where object_type='report'
	`).Scan(&auditCount, &conflicts))
	require.Equal(t, 3, auditCount)
	require.Equal(t, 2, conflicts)
}

func newReportWriteFixture(t *testing.T) sharedEntityFixture {
	t.Helper()

	pool := testpostgres.NewPool(t, testMigrations)
	accountID := uuid.New()
	_, err := pool.Exec(t.Context(), `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'editor', 'Editor', 'local', 'editor', 'unused')
	`, accountID)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	reports := handlers.NewReportsHandler(
		service.NewReportReader(pool),
		service.NewReportWriter(pool, log),
		nil,
		log,
	)
	router := httplib.NewRouter()
	routes := common.NewPermRouter(router)
	routes.Get("/reports", auth.PermReportsRead, reports.List)
	routes.Get("/reports/{id}", auth.PermReportsRead, reports.Get)
	http2.RegisterReportEditingRoutes(
		routes,
		reports,
		1<<20,
		middlewares.CSRF("https://web.example.test"),
	)

	return sharedEntityFixture{
		pool: pool,
		mux:  router.Mux(),
		actor: auth.Principal{
			AccountID: accountID,
			Role:      auth.RoleEditor,
			Login:     "editor",
			Method:    audit.MethodToken,
		},
	}
}

func TestPostgresReportWriteDashboardClicks(t *testing.T) {
	t.Parallel()

	const (
		recordsSource = `{"id":"data","component":"src.http","properties":{"card_uuid":"https://example.test/data"}}`
		recordsLua    = `{"id":"data","component":"xf.lua","inputs":["source"],"properties":{
			"script":"return { data = {{ value = 7 }} }",
			"outputs":[{"name":"data","columns":[{"name":"value","type":"integer"}]}]
		}}`
		recordsSQL = `{"id":"data","component":"xf.sql","inputs":["source"],"output":"data","properties":{"sql":"select 7 as value"}}`
		rows       = `"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"data"}]}]`
		filter     = `{"action":"filter","param":"amount","field":"value"}`
		open       = `{"action":"open_report","report":"Details","params":{"amount":"value"}}`
		blockPath  = "/nodes/2/properties/layout/"
		tabClick   = blockPath + "tabs/0/rows/0/blocks/0/on_click"
		rowClick   = blockPath + "rows/0/blocks/0/on_click"
	)

	f := newReportWriteFixture(t)
	makeBody := func(source, paramType, action string, tab bool) string {
		t.Helper()

		input := strings.Replace(
			recordsSource,
			`"id":"data"`,
			`"id":"source"`,
			1,
		)
		body := strings.Replace(
			reportWriteBody,
			recordsSource,
			input+","+source,
			1,
		)

		if paramType != "" {
			params := `"parameters":[{"name":"amount","type":"` + paramType + `"}],"nodes":[`

			body = strings.Replace(body, `"nodes":[`, params, 1)
		}

		if action == "" {
			return body
		}

		blocks := strings.Replace(
			rows,
			`"table":"data"`,
			`"table":"data","on_click":`+action,
			1,
		)
		if tab {
			blocks = `"tabs":[{"id":"overview","title":"Обзор",` + blocks + `}]`
		}

		return strings.Replace(body, rows, blocks, 1)
	}

	validate := func(body string, status int, pointer, code string) {
		t.Helper()

		rec := f.call(
			t,
			http.MethodPost,
			reportWritePath+"/validate",
			body,
			"",
			status,
		)
		if status != http.StatusOK {
			require.Contains(t, rec.Body.String(), `"path":"`+pointer+`"`)
			require.Contains(t, rec.Body.String(), `"code":"`+code+`"`)
		}
	}

	validate(
		makeBody(recordsSQL, "", filter, false),
		http.StatusUnprocessableEntity,
		rowClick+"/param",
		"param_unknown",
	)
	validate(
		makeBody(recordsLua, "string", filter, true),
		http.StatusUnprocessableEntity,
		tabClick+"/field",
		"param_type",
	)

	unknownField := strings.Replace(filter, `"value"`, `"unknown"`, 1)
	validate(
		makeBody(recordsLua, "integer", unknownField, false),
		http.StatusUnprocessableEntity,
		rowClick+"/field",
		"click_field_not_found",
	)
	validate(
		makeBody(recordsLua, "number", filter, true),
		http.StatusOK,
		"",
		"",
	)
	validate(
		makeBody(recordsSQL, "string", filter, true),
		http.StatusOK,
		"",
		"",
	)

	invalidURL := makeBody(
		recordsSQL,
		"",
		`{"action":"url","url":"ftp://docs.example.test/report"}`,
		false,
	)
	rec := f.call(
		t,
		http.MethodPost,
		reportWritePath,
		invalidURL,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, rec.Body.String(), `"path":"`+rowClick+`/url"`)

	validate(
		makeBody(recordsSQL, "", open, true),
		http.StatusUnprocessableEntity,
		tabClick+"/report",
		"report_not_found",
	)

	target := strings.Replace(
		makeBody(recordsSQL, "integer", "", false),
		`"name":"Sales"`,
		`"name":"Details"`,
		1,
	)
	f.call(t, http.MethodPost, reportWritePath, target, "", http.StatusCreated)
	validate(makeBody(recordsSQL, "", open, true), http.StatusOK, "", "")

	self := strings.Replace(
		makeBody(recordsSQL, "integer", open, true),
		`"name":"Sales"`,
		`"name":"Details"`,
		1,
	)
	validate(
		self,
		http.StatusUnprocessableEntity,
		tabClick+"/report",
		"same_report",
	)

	unknownParam := strings.Replace(open, `"amount"`, `"bad~/name"`, 1)
	validate(
		makeBody(recordsSQL, "", unknownParam, true),
		http.StatusUnprocessableEntity,
		tabClick+"/params/bad~0~1name",
		"param_unknown",
	)

	_, err := f.pool.Exec(
		t.Context(),
		"update reports set archived = true where name = 'Details'",
	)
	require.NoError(t, err)
	validate(
		makeBody(recordsSQL, "", open, true),
		http.StatusUnprocessableEntity,
		tabClick+"/report",
		"report_not_found",
	)
}

func TestPostgresReportWriteConflicts(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	second := f

	second.actor.AccountID = uuid.New()
	second.actor.Login = "editor2"

	_, err := f.pool.Exec(t.Context(), `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'editor2', 'Editor', 'local', 'editor', 'unused')
	`, second.actor.AccountID)
	require.NoError(t, err)

	ctx := t.Context()
	results := make(chan *httptest.ResponseRecorder, 2)
	lowercase := strings.Replace(
		reportWriteBody,
		`"name":"Sales"`,
		`"name":"sales"`,
		1,
	)

	go func() { results <- f.request(ctx, http.MethodPost, reportWritePath, reportWriteBody, "") }()
	go func() { results <- second.request(ctx, http.MethodPost, reportWritePath, lowercase, "") }()

	created, conflict := <-results, <-results
	if created.Code == http.StatusConflict {
		created, conflict = conflict, created
	}

	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	require.Equal(t, http.StatusConflict, conflict.Code, conflict.Body.String())

	path, etag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)
	body := reportWriteBody

	if strings.Contains(created.Body.String(), `"name":"sales"`) {
		body = lowercase
	}

	_, err = f.pool.Exec(ctx, "update reports set everyone_mask=5")
	require.NoError(t, err)

	go func() { results <- f.request(ctx, http.MethodPut, path, body, etag) }()
	go func() { results <- second.request(ctx, http.MethodPut, path, body, etag) }()

	first, last := <-results, <-results
	require.ElementsMatch(
		t,
		[]int{http.StatusOK, http.StatusConflict},
		[]int{first.Code, last.Code},
		"%s / %s",
		first.Body.String(),
		last.Body.String(),
	)
}

func TestPostgresReportActive(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	created := f.call(
		t,
		http.MethodPost,
		reportWritePath,
		reportWriteBody,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	etag := created.Header().Get(httplib.HeaderETag)

	type detail struct {
		Active *bool           `json:"active"`
		DSL    json.RawMessage `json:"dsl"`
	}

	check := func(rec *httptest.ResponseRecorder, want bool) string {
		t.Helper()

		var body detail

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, &want, body.Active)

		var dsl struct {
			Active bool `json:"active"`
		}

		require.NoError(t, json.Unmarshal(body.DSL, &dsl))
		require.Equal(t, want, dsl.Active)
		require.Contains(
			t,
			string(body.DSL),
			`"x-ui":{"note":"\u0000","number":1e200000}`,
		)

		return string(body.DSL)
	}
	original := check(created, false)
	stale := strings.Replace(
		original,
		`"name":"Sales"`,
		`"name":"Sales","active":true`,
		1,
	)

	var enabled string

	for _, active := range []bool{false, true} {
		raw := original
		if !active {
			raw = stale
		}

		_, err := f.pool.Exec(
			t.Context(),
			`update reports set active=$1,dsl=$2,everyone_mask=3`,
			active,
			raw,
		)
		require.NoError(t, err)

		for _, role := range []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin} {
			caller := f

			caller.actor.Role = role
			if role == auth.RoleViewer {
				caller.actor.AccountID = uuid.New()
				_, err = f.pool.Exec(
					t.Context(),
					"insert into accounts(id,login,role,source) values ($1,$2,'viewer','local')",
					caller.actor.AccountID,
					caller.actor.AccountID.String(),
				)
				require.NoError(t, err)
			}

			list := caller.call(
				t,
				http.MethodGet,
				reportWritePath,
				"",
				"",
				http.StatusOK,
			)

			var rows struct {
				Items []detail `json:"items"`
			}

			require.NoError(t, json.Unmarshal(list.Body.Bytes(), &rows))

			if role == auth.RoleViewer && !active {
				require.Empty(t, rows.Items)
				caller.call(
					t,
					http.MethodGet,
					path,
					"",
					"",
					http.StatusNotFound,
				)

				continue
			}

			require.Len(t, rows.Items, 1)
			require.Equal(t, &active, rows.Items[0].Active)

			rec := caller.call(t, http.MethodGet, path, "", "", http.StatusOK)
			if role == auth.RoleViewer {
				require.Contains(t, rec.Body.String(), `"active":true`)
				require.NotContains(t, rec.Body.String(), `"dsl"`)

				continue
			}

			require.Equal(t, etag, rec.Header().Get(httplib.HeaderETag))

			if dsl := check(rec, active); active {
				enabled = dsl
			}
		}

		var stored string

		require.NoError(
			t,
			f.pool.QueryRow(t.Context(), "select dsl from reports").
				Scan(&stored),
		)
		require.Equal(t, raw, stored)
	}

	save := func(method, suffix, body string, want bool) {
		t.Helper()

		rec := f.call(t, method, path+suffix, body, etag, http.StatusOK)
		check(rec, want)

		var active, stored bool

		require.NoError(t, f.pool.QueryRow(t.Context(), `
			select active, coalesce((report_dsl_for_queries(dsl)->>'active')::boolean, false)
			from reports
		`).Scan(&active, &stored))
		require.Equal(t, want, active)
		require.Equal(t, want, stored)

		etag = rec.Header().Get(httplib.HeaderETag)
	}
	edited := strings.Replace(enabled, `"title":"Sales"`, `"title":"New"`, 1)
	save(http.MethodPut, "", `{"dsl":`+edited+`}`, true)

	disabled := strings.Replace(enabled, `"active":true`, `"active":false`, 1)
	save(http.MethodPut, "", `{"dsl":`+disabled+`}`, false)
	save(http.MethodPut, "", `{"dsl":`+enabled+`}`, true)
	save(http.MethodPut, "", reportWriteBody, false)
	save(http.MethodPost, "/rollback", `{"version":2}`, true)
	save(http.MethodPost, "/rollback", `{"version":1}`, false)

	var history string

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select dsl from report_versions where version=1").
			Scan(&history),
	)
	require.NotContains(t, history, `"active"`)

	_, err := f.pool.Exec(t.Context(), "update reports set active=true")
	require.NoError(t, err)
	save(http.MethodPost, "/archive", `{}`, false)
}
