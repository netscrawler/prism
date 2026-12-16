package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/service"
	"support_bot/internal/testpostgres"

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

func TestPostgresLKReportWrite(t *testing.T) {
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

	ok := f.call(
		t,
		http.MethodPost,
		reportWritePath+"/validate",
		reportWriteBody,
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"valid":true,"fields":[]}`, ok.Body.String())

	created := f.call(
		t,
		http.MethodPost,
		reportWritePath,
		withLinks,
		"",
		http.StatusCreated,
	)
	path, etag := created.Header().Get("Location"), created.Header().Get("ETag")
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
	require.Equal(t, updated.Header().Get("ETag"), conflictBody.ETag)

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
		updated.Header().Get("ETag"),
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

	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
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
	routes := authmw.NewPermRouter(router)
	registerReportWriteRoutes(
		routes,
		reports,
		1<<20,
		authmw.CSRF("https://lk.example.test"),
	)
	registerReportVersionReadRoutes(routes, reports)
	registerPublicLinkManagementRoutes(routes, reports)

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

func TestPostgresLKReportWriteConflicts(t *testing.T) {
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

	path, etag := created.Header().Get("Location"), created.Header().Get("ETag")
	body := reportWriteBody

	if strings.Contains(created.Body.String(), `"name":"sales"`) {
		body = lowercase
	}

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
