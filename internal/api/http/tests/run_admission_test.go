package tests

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type unavailableReportProvider struct{}

func (unavailableReportProvider) GenerateReport(
	context.Context,
	[32]byte,
	service.PublicRequest,
	func() error,
) (service.PublicReport, error) {
	return service.PublicReport{}, runqueue.ErrExecutorUnavailable
}

func TestPublicReportLimitsTrustedClientIPBeforeLookup(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	server := http2.New(
		&http2.Config{},
		&web.Config{},
		handlers.NewHandler(notFoundProvider{}, log),
		http2.WebDeps{
			Trusted: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		},
		log,
	)

	call := func(client string, want int) *httptest.ResponseRecorder {
		t.Helper()

		rec := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/public/report/invalid-id",
			http.NoBody,
		)

		request.RemoteAddr = "192.0.2.1:1234"
		request.Header.Set(httplib.XForwardedFor, client)
		server.Router().Mux().ServeHTTP(rec, request)
		require.Equal(t, want, rec.Code)

		return rec
	}

	for range 20 {
		call("2001:db8::1", http.StatusNotFound)
	}

	require.NotEmpty(
		t,
		call(
			"2001:db8::1",
			http.StatusTooManyRequests,
		).Header().
			Get(httplib.RetryAfter),
	)
	call("2001:db8::2", http.StatusNotFound)
}

func TestPublicReportRejectsWhenExecutorUnavailable(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	server := http2.New(
		&http2.Config{}, &web.Config{},
		handlers.NewHandler(unavailableReportProvider{}, log),
		http2.WebDeps{}, log,
	)

	for token, status := range map[string]int{
		"invalid-id": http.StatusNotFound,
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA": http.StatusServiceUnavailable,
	} {
		rec := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/public/report/"+token,
			http.NoBody,
		)
		server.Router().Mux().ServeHTTP(rec, request)
		require.Equal(t, status, rec.Code)
	}
}

const (
	testDraftDSL = `{
 "x-ui":{"note":"\u0000","number":1e200000},"schema_version":2,"name":"draft","title":"Draft","evaluation":"false","dedup":true,
 "nodes":[
  {"id":"pg","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}},
  {"id":"out","component":"snk.report","inputs":["pg"],"properties":{
   "title":"Draft","formats":["csv"],"layout":{"page":{"orientation":"portrait"},
   "rows":[{"blocks":[{"id":"sample","type":"table","w":12,"table":"pg"}]}]}}}
 ]
}`
)

func (f *webRunFixture) draft(
	t *testing.T, token, key, body string, status int, code string,
) *httptest.ResponseRecorder {
	t.Helper()

	return f.postRun(t, "/api/v1/runs/test", token, key, body, status, code)
}

func TestPostgresDraftAdmission(t *testing.T) {
	f, _ := newPreviewFixture(t)
	owner, editor := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	_, admin := f.account(t, auth.RoleAdmin)

	const key = "test-draft-key-0001"

	const body = `{"mode":"test","dsl":` + testDraftDSL + `}`

	accepted := f.draft(t, editor, key, body, 202, "")
	validateOpenAPIResponse(t, "POST /api/v1/runs/test", accepted)

	id := acceptedRunID(t, accepted)
	checkQueuedRun(t, f.pool, id, "test", true, nil)

	var snapshot runqueue.Snapshot

	require.NoError(t, f.pool.QueryRow(t.Context(), `
   select snapshot from runs where id=$1 and author_id=$2 and report_id is null
   and report_revision is null and report_name='draft'
   and not exists (select 1 from reports)
   and not exists (select 1 from report_versions)
 `, id, owner).Scan(&snapshot))
	//nolint:testifylint // Проверяем точные байты, JSONEq преобразует числа x-ui во float64.
	require.Equal(t, testDraftDSL, snapshot.DraftDSL)
	require.Equal(t, "draft", snapshot.ReportName)
	require.Empty(t, snapshot.ReportVersion)
	require.Len(t, snapshot.Connections, 1)
	require.Equal(
		t,
		id,
		acceptedRunID(t, f.draft(t, editor, key, body, 202, "")),
	)
	f.draft(
		t,
		editor,
		key,
		strings.Replace(body, "SELECT 1", "SELECT 2", 1),
		409,
		"idempotency_conflict",
	)
	f.draft(t, editor, uuid.NewString(), body, 409, "run_in_progress")
	f.draft(t, viewer, key, body, 403, "permission_denied")
	execArtifactSQL(
		t,
		f,
		"update accounts set role='viewer' where id=$1",
		owner,
	)
	f.draft(t, editor, key, body, 403, "permission_denied")
	f.draft(t, admin, key, body, 202, "")

	_, another := f.account(t, auth.RoleEditor)
	full := f.draft(t, another, key, body, 429, "queue_full")
	require.Equal(t, "5", full.Header().Get(httplib.RetryAfter))
}

func TestPostgresDraftValidation(t *testing.T) {
	f, _ := newPreviewFixture(t)
	_, editor := f.account(t, auth.RoleEditor)

	const (
		key  = "test-draft-key-0002"
		body = `{"mode":"test","export_nodes":["out"],"dsl":` + testDraftDSL + `}`
	)

	f.draft(t, editor, "", body, 400, "bad_request")
	f.draft(t, editor, key, `{"mode":"test"}`, 400, "bad_request")
	f.draft(t, editor, key, `{"mode":"manual","dsl":{}}`, 400, "")
	f.draft(
		t,
		editor,
		key,
		`{"mode":"test","dsl":{}}`,
		422,
		"validation_failed",
	)

	for _, field := range []string{
		`"report_revision":1`,
		`"report_id":"` + uuid.NewString() + `"`,
		`"report_id":"` + uuid.Nil.String() + `","report_revision":1`,
		`"report_revision":null`,
		`"destination":"telegram"`,
		`"confirm":true`,
		`"scope":"branch"`,
	} {
		f.draft(t, editor, key, "{"+field+","+body[1:], 400, "")
	}

	invalid := strings.Replace(
		body,
		`"nodes":[`,
		`"nodes":[{"id":"extra","component":"src.postgres","connection":"absent","properties":{"query":"SELECT 1"}},`,
		1,
	)
	bad := f.draft(t, editor, key, invalid, 422, "validation_failed")
	require.Contains(t, bad.Body.String(), "/dsl/nodes/0/connection")

	invalid = strings.Replace(
		body,
		`["out"]`,
		`["pg"],"params":{"absent":1},"period":{"preset":"unknown"}`,
		1,
	)
	bad = f.draft(t, editor, key, invalid, 422, "validation_failed")

	for _, path := range []string{"/period", "/params/absent", "/export_nodes"} {
		require.Contains(t, bad.Body.String(), path)
	}
}

func TestPostgresDraftWithReport(t *testing.T) {
	f, _ := newPreviewFixture(t)
	_, editor := f.account(t, auth.RoleEditor)
	report := f.report(t, "pdf", false, false)

	const key = "test-draft-key-0003"

	dsl := strings.Replace(
		testDraftDSL,
		`"name":"draft"`,
		`"name":"draft","uses_period":true,"parameters":[{"name":"amount","type":"integer","required":true}]`,
		1,
	)
	body := `{"mode":"test","report_id":"` + report.String() + `","report_revision":1,"period":{"preset":"week"},"params":{"amount":2},"export_nodes":["out"],"dsl":` + dsl + `}`
	id := acceptedRunID(t, f.draft(t, editor, key, body, 202, ""))

	var snapshot runqueue.Snapshot

	require.NoError(t, f.pool.QueryRow(t.Context(), `
 select j.snapshot from runs j join reports r on j.report_id=r.id
 where j.id=$1 and r.id=$2 and j.report_revision=1 and r.dsl->>'title'='Report'
 `, id, report).Scan(&snapshot))
	require.Equal(t, dsl, snapshot.DraftDSL)
	require.Equal(t, report, snapshot.ReportID)
	require.NotNil(t, snapshot.Period)
	require.Equal(t, "week", string(snapshot.Period.Preset))
	require.JSONEq(
		t,
		`{"values":{"amount":2},"sources":{"amount":"request"}}`,
		string(snapshot.Params),
	)
	require.Equal(t, []string{"out"}, snapshot.ExportNodes)
	f.request(
		t,
		report,
		editor,
		uuid.NewString(),
		`{"mode":"test","report_revision":1}`,
		409,
		"run_in_progress",
	)
	execArtifactSQL(t, f, "update reports set revision=2 where id=$1", report)
	require.Equal(
		t,
		id,
		acceptedRunID(t, f.draft(t, editor, key, body, 202, "")),
	)
	f.draft(t, editor, uuid.NewString(), body, 409, "version_conflict")
	execArtifactSQL(
		t,
		f,
		"update reports set archived=true where id=$1",
		report,
	)
	f.draft(t, editor, key, body, 409, "report_archived")
}
