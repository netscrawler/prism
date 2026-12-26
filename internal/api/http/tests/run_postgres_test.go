package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/artifact"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"
	botservice "prism/internal/tg_bot/service"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresRunReplayChecksAccessBeforeQueue(t *testing.T) {
	fixture := newWebRunFixture(t, 1)
	viewer, token := fixture.account(t, auth.RoleViewer)
	report := fixture.report(t, "csv", true, false)

	const (
		body = `{"mode":"file","report_revision":1}`
		key  = "readable-run-replay-key"
	)

	accepted := fixture.request(
		t,
		report,
		token,
		key,
		body,
		http.StatusAccepted,
		"",
	)
	validateOpenAPIResponse(t, "POST /api/v1/reports/{id}/runs", accepted)

	runID := acceptedRunID(t, accepted)
	require.Equal(
		t,
		"/api/v1/runs/"+runID.String(),
		accepted.Header().Get(httplib.Location),
	)

	_, err := fixture.pool.Exec(
		t.Context(),
		"update reports set revision = 2 where id = $1",
		report,
	)
	require.NoError(t, err)

	fixture.ready = false

	replay := fixture.request(
		t,
		report,
		token,
		key,
		body,
		http.StatusAccepted,
		"",
	)
	require.Equal(t, runID, acceptedRunID(t, replay))
	require.Equal(
		t,
		accepted.Header().Get(httplib.Location),
		replay.Header().Get(httplib.Location),
	)
	fixture.request(
		t,
		report,
		token,
		key,
		`{"mode":"file","report_revision":2}`,
		http.StatusConflict,
		"idempotency_conflict",
	)
	fixture.request(
		t,
		report,
		token,
		"new-key-old-revision",
		body,
		http.StatusConflict,
		"version_conflict",
	)
	fixture.request(
		t,
		report,
		token,
		"new-key-revision-two",
		`{"mode":"file","report_revision":2}`,
		http.StatusServiceUnavailable,
		"executor_unavailable",
	)

	fixture.ready = true

	other := fixture.report(t, "csv", true, false)
	full := fixture.request(
		t,
		other,
		token,
		"new-key-queue-full",
		body,
		http.StatusTooManyRequests,
		"queue_full",
	)
	require.Equal(t, "5", full.Header().Get(httplib.RetryAfter))

	_, err = fixture.pool.Exec(
		t.Context(),
		"update reports set everyone_mask = 0 where id = $1",
		report,
	)
	require.NoError(t, err)
	fixture.request(
		t,
		report,
		token,
		key,
		body,
		http.StatusNotFound,
		"not_found",
	)

	var runs, keys int

	require.NoError(t, fixture.pool.QueryRow(t.Context(), `
		select (select count(*) from runs where author_id = $1),
		       (select count(*) from idempotency_keys where account_id = $1)
	`, viewer).Scan(&runs, &keys))
	require.Equal(t, []int{1, 1}, []int{runs, keys})
	fixture.checkRunAudit(t, viewer, string(audit.MethodToken), runID, 1, 2)
}

func TestPostgresRunModesAndConflicts(t *testing.T) {
	fixture := newWebRunFixture(t, 20)
	editor, token := fixture.account(t, auth.RoleEditor)
	_, second := fixture.account(t, auth.RoleAdmin)
	_, viewer := fixture.account(t, auth.RoleViewer)
	report := fixture.report(t, "csv", true, false)
	archived := fixture.report(t, "csv", false, true)
	inactive := fixture.report(t, "csv", false, false)
	dashboard := fixture.report(t, "html", true, false)

	const (
		file         = `{"mode":"file","report_revision":1}`
		telegram     = `{"mode":"telegram","report_revision":1}`
		testFile     = `{"mode":"test","report_revision":1}`
		testTelegram = `{"mode":"test","report_revision":1,"destination":"telegram"}`
		manual       = `{"mode":"manual","report_revision":1,"confirm":true}`
	)

	for _, body := range []string{file, telegram, testFile, testTelegram, manual} {
		fixture.request(
			t,
			archived,
			token,
			uuid.NewString(),
			body,
			http.StatusConflict,
			"report_archived",
		)
	}

	fixture.request(
		t,
		archived,
		viewer,
		uuid.NewString(),
		file,
		http.StatusNotFound,
		"not_found",
	)

	for _, body := range []string{file, telegram, manual} {
		fixture.request(
			t,
			inactive,
			token,
			uuid.NewString(),
			body,
			http.StatusConflict,
			"report_inactive",
		)
	}

	fixture.request(
		t,
		report,
		viewer,
		uuid.NewString(),
		testFile,
		http.StatusForbidden,
		"permission_denied",
	)
	fixture.request(
		t,
		report,
		viewer,
		uuid.NewString(),
		manual,
		http.StatusForbidden,
		"permission_denied",
	)
	fixture.request(
		t,
		report,
		token,
		uuid.NewString(),
		telegram,
		http.StatusConflict,
		"telegram_not_linked",
	)
	fixture.request(
		t,
		report,
		token,
		uuid.NewString(),
		`{"mode":"manual","report_revision":1}`,
		http.StatusBadRequest,
		"confirmation_required",
	)
	fixture.request(
		t,
		report,
		token,
		uuid.NewString(),
		manual,
		http.StatusUnprocessableEntity,
		"validation_failed",
	)

	const testKey = "inactive-test-run-1"

	test := fixture.request(
		t,
		inactive,
		token,
		testKey,
		testFile,
		http.StatusAccepted,
		"",
	)
	testID := acceptedRunID(t, test)
	replayDefault := fixture.request(
		t,
		inactive,
		token,
		testKey,
		`{"mode":"test","report_revision":1,"destination":"file"}`,
		http.StatusAccepted,
		"",
	)
	require.Equal(t, testID, acceptedRunID(t, replayDefault))
	checkQueuedRun(t, fixture.pool, testID, "test", true, nil)

	_, err := fixture.pool.Exec(
		t.Context(),
		"update accounts set telegram_id = 123456 where id = $1",
		editor,
	)
	require.NoError(t, err)
	fixture.request(
		t,
		dashboard,
		token,
		uuid.NewString(),
		telegram,
		http.StatusUnprocessableEntity,
		"nothing_to_deliver",
	)
	fixture.request(
		t,
		dashboard,
		token,
		uuid.NewString(),
		testTelegram,
		http.StatusUnprocessableEntity,
		"nothing_to_deliver",
	)

	const telegramKey = "personal-telegram-1"

	tg := fixture.request(
		t,
		report,
		token,
		telegramKey,
		telegram,
		http.StatusAccepted,
		"",
	)
	checkQueuedRun(
		t,
		fixture.pool,
		acceptedRunID(t, tg),
		"web",
		false,
		new(int64(123456)),
	)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update accounts set telegram_id = null where id = $1",
		editor,
	)
	require.NoError(t, err)
	fixture.request(
		t,
		report,
		token,
		telegramKey,
		telegram,
		http.StatusConflict,
		"telegram_not_linked",
	)
	fixture.request(
		t,
		report,
		token,
		uuid.NewString(),
		file,
		http.StatusConflict,
		"run_in_progress",
	)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update reports set active = false where id = $1",
		report,
	)
	require.NoError(t, err)
	fixture.request(
		t,
		report,
		token,
		telegramKey,
		telegram,
		http.StatusConflict,
		"report_inactive",
	)
	fixture.request(
		t,
		dashboard,
		token,
		uuid.NewString(),
		manual,
		http.StatusAccepted,
		"",
	)
	fixture.request(
		t,
		dashboard,
		second,
		uuid.NewString(),
		manual,
		http.StatusConflict,
		"production_run_in_progress",
	)

	downgradeReport := fixture.report(t, "csv", true, false)

	const downgradeKey = "privileged-before-downgrade"

	fixture.request(
		t,
		downgradeReport,
		token,
		downgradeKey,
		testFile,
		http.StatusAccepted,
		"",
	)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update accounts set role = 'viewer' where id = $1",
		editor,
	)
	require.NoError(t, err)
	fixture.request(
		t,
		downgradeReport,
		token,
		downgradeKey,
		testFile,
		http.StatusForbidden,
		"permission_denied",
	)
}

func TestPostgresRunRejectsInvalidRequestBeforeEnqueue(t *testing.T) {
	fixture := newWebRunFixture(t, 4)
	_, token := fixture.account(t, auth.RoleEditor)
	report := fixture.report(t, "csv", true, false)
	bad := fixture.request(t, report, token, uuid.NewString(), `{
		"mode":"file","report_revision":1,
		"period":{"preset":"today","from":"2026-01-15T00:00:00Z"},
		"export_nodes":["out","out","unknown"],"params":{"one":true,"two":2}
	}`, http.StatusUnprocessableEntity, "validation_failed")

	for _, path := range []string{"/period", "/params/one", "/params/two", "/export_nodes"} {
		require.Contains(t, bad.Body.String(), path)
	}

	for _, body := range []string{
		`{"mode":"file","report_revision":1,"export_nodes":[]}`,
		`{"mode":"manual","report_revision":1,"confirm":true,"export_nodes":["out"]}`,
	} {
		bad := fixture.request(
			t,
			report,
			token,
			uuid.NewString(),
			body,
			http.StatusUnprocessableEntity,
			"validation_failed",
		)
		require.Contains(t, bad.Body.String(), `"path":"/export_nodes"`)
	}

	fixture.request(
		t,
		report,
		"",
		uuid.NewString(),
		`{"mode":`,
		http.StatusBadRequest,
		"invalid_json",
	)
	fixture.request(
		t,
		report,
		"",
		"",
		`{"mode":"file","report_revision":1}`,
		http.StatusBadRequest,
		"bad_request",
	)
	fixture.request(
		t,
		report,
		"",
		uuid.NewString(),
		`{"mode":"file","report_revision":1,"period":null}`,
		http.StatusBadRequest,
		"invalid_json",
	)
	fixture.request(
		t,
		report,
		"",
		uuid.NewString(),
		`{"mode":"file","report_revision":1}`,
		http.StatusUnauthorized,
		"unauthorized",
	)
}

func TestPostgresBotReportPermissions(t *testing.T) {
	f := newWebRunFixture(t, 1)
	editor, _ := f.account(t, auth.RoleEditor)
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: editor, Role: auth.RoleEditor},
	)
	id := f.report(t, "csv", true, false)
	svc := botservice.NewReportService(
		f.admission,
		store.NewReportStore(f.pool),
		store.NewRunStore(f.pool, 0),
		slog.New(slog.DiscardHandler),
		time.UTC,
	)
	_, err := f.pool.Exec(
		ctx,
		"update reports set everyone_mask=2 where id=$1",
		id,
	)
	require.NoError(t, err)

	info, err := svc.GetReportInfo(ctx, id)
	require.NoError(t, err)
	require.True(t, info.Restricted)
	require.NotContains(t, info.String(), "Расписание")

	_, _, err = svc.ListRuns(ctx, id, 10)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = f.pool.Exec(
		ctx,
		"update reports set everyone_mask=0 where id=$1",
		id,
	)
	require.NoError(t, err)

	_, err = svc.GetReportInfo(ctx, id)
	require.ErrorIs(t, err, models.ErrNotFound)
}

func TestPostgresBotRunReplaysPinnedRevisionAndRechecksViewerAccess(
	t *testing.T,
) {
	fixture := newWebRunFixture(t, 3)
	viewer, _ := fixture.account(t, auth.RoleViewer)

	const telegramID int64 = 123456789

	report := fixture.report(t, "csv", true, false)
	hidden := fixture.report(t, "csv", true, false)
	htmlOnly := fixture.report(t, "html", true, false)

	_, err := fixture.pool.Exec(
		t.Context(),
		"update accounts set telegram_id = $1 where id = $2",
		telegramID,
		viewer,
	)
	require.NoError(t, err)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update reports set everyone_mask = 1 where id = $1",
		hidden,
	)
	require.NoError(t, err)

	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: viewer, Role: auth.RoleViewer},
	)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: viewer, Login: "viewer", Method: audit.MethodBot},
	)

	repo := store.NewReportStore(fixture.pool)
	page, total, err := repo.LoadPaged(ctx, 1, viewer, false)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.ElementsMatch(
		t,
		[]uuid.UUID{report, htmlOnly},
		[]uuid.UUID{page[0].ID, page[1].ID},
	)

	request := runqueue.RunRequest{
		ReportID:       report,
		Mode:           string(models.RunKindTelegram),
		ReportRevision: 1,
		Period:         &models.PeriodRequest{Preset: new("yesterday")},
	}

	const replayKey = "telegram:1234:00000000000000000001"

	runID, err := fixture.admission.EnqueueBot(
		ctx,
		replayKey,
		request,
		telegramID,
	)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, runID)

	// Старый ключ уже содержит отпечаток запроса с прежним именем режима.
	legacyRequest := request

	legacyRequest.Mode = "lk"

	const legacyKey = "telegram:1234:00000000000000000000"

	_, err = fixture.queue.AcceptIdempotent(
		ctx,
		viewer,
		legacyKey,
		legacyRequest,
		func(context.Context, *sqlcgen.Queries) error { return nil },
		func(context.Context, *sqlcgen.Queries, runqueue.RunRequest) (uuid.UUID, error) {
			return runID, nil
		},
	)
	require.NoError(t, err)

	legacyRunID, err := fixture.admission.EnqueueBot(
		ctx,
		legacyKey,
		request,
		telegramID,
	)
	require.NoError(t, err)
	require.Equal(t, runID, legacyRunID)

	_, err = fixture.pool.Exec(
		ctx,
		"update reports set revision = 2 where id = $1",
		report,
	)
	require.NoError(t, err)

	fixture.ready = false

	repeated, err := fixture.admission.EnqueueBot(
		ctx,
		replayKey,
		request,
		telegramID,
	)
	require.NoError(t, err)
	require.Equal(t, runID, repeated)

	_, err = fixture.admission.EnqueueBot(
		ctx,
		"telegram:1234:00000000000000000002",
		request,
		telegramID,
	)
	require.ErrorAs(t, err, new(*models.VersionConflictError))

	_, err = fixture.admission.EnqueueBot(ctx, replayKey, request, telegramID+1)
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)

	fixture.ready = true

	var (
		kind, preset, method string
		revision, chatID     int64
	)

	require.NoError(t, fixture.pool.QueryRow(ctx, `
		select kind, report_revision, (snapshot->>'telegram_chat_id')::bigint,
		       snapshot->'period'->>'preset', a.method
		from runs, audit_events a where runs.id = $1 and a.object_key = runs.id::text
	`, runID).Scan(&kind, &revision, &chatID, &preset, &method))
	require.Equal(t, string(models.RunKindTelegram), kind)
	require.EqualValues(t, 1, revision)
	require.Equal(t, telegramID, chatID)
	require.Equal(t, "yesterday", preset)
	require.Equal(t, string(audit.MethodBot), method)

	request.ReportID = hidden
	_, err = fixture.admission.EnqueueBot(
		ctx,
		"telegram:1234:00000000000000000003",
		request,
		telegramID,
	)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	request.ReportID = htmlOnly
	_, err = fixture.admission.EnqueueBot(
		ctx,
		"telegram:1234:00000000000000000004",
		request,
		telegramID,
	)
	require.ErrorIs(t, err, store.ErrNothingToDeliver)

	request.ReportID, request.ReportRevision, request.Mode = report, 2, string(
		models.RunKindTest,
	)
	_, err = fixture.admission.EnqueueBot(
		ctx,
		"telegram:1234:00000000000000000005",
		request,
		telegramID,
	)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = fixture.pool.Exec(
		ctx,
		"update reports set everyone_mask = 0 where id = $1",
		report,
	)
	require.NoError(t, err)

	request.ReportRevision, request.Mode = 1, string(models.RunKindTelegram)
	_, err = fixture.admission.EnqueueBot(ctx, replayKey, request, telegramID)
	require.ErrorIs(t, err, models.ErrNotFound)
	fixture.checkRunAudit(t, viewer, string(audit.MethodBot), runID, 4, 1)
}

type webRunFixture struct {
	pool         *pgxpool.Pool
	mux          http.Handler
	sessions     *auth.Sessions
	admission    *service.RunAdmission
	queue        *runqueue.Queue
	artifacts    *artifact.Store
	artifactPath string
	ready        bool
}

func (f *webRunFixture) checkRunAudit(
	t *testing.T,
	author uuid.UUID,
	method string,
	run uuid.UUID,
	wantDenied, wantConflicts int,
) {
	t.Helper()

	var accepted, denied, conflicts, total int

	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select count(*) filter (where method = $2 and result = 'success' and object_key = $3 and details = '{}'::jsonb),
		       count(*) filter (where method = $2 and result = 'denied' and object_key = '' and details = '{}'::jsonb),
		       count(*) filter (where method = $2 and result = 'conflict' and object_key = '' and details = '{}'::jsonb),
		       count(*)
		from audit_events where actor_id = $1 and action = 'run.create' and object_type = 'run'
	`, author, method, run.String()).Scan(&accepted, &denied, &conflicts, &total))
	require.Equal(
		t,
		[]int{1, wantDenied, wantConflicts, 1 + wantDenied + wantConflicts},
		[]int{accepted, denied, conflicts, total},
	)
}

func newWebRunFixture(t *testing.T, queueSize int) *webRunFixture {
	t.Helper()

	return newWebRunFixtureWithSnapshots(
		t,
		queueSize,
		func(*pgxpool.Pool) store.RunSnapshots {
			return store.RunSnapshots{}
		},
	)
}

func newWebRunFixtureWithSnapshots(
	t *testing.T,
	queueSize int,
	snapshots func(*pgxpool.Pool) store.RunSnapshots,
) *webRunFixture {
	t.Helper()

	pool := testpostgres.NewPool(t, testMigrations)
	log := slog.New(slog.DiscardHandler)
	artifactPath := t.TempDir()
	artifacts := artifact.NewStore(pool, artifactPath, 1<<20)
	require.NoError(t, artifacts.Prepare())

	fixture := &webRunFixture{
		pool:         pool,
		sessions:     auth.NewSessions(pool),
		ready:        true,
		artifacts:    artifacts,
		artifactPath: artifactPath,
	}
	deps := testWeb(log)

	deps.Sessions = fixture.sessions
	deps.Reports = handlers.NewReportsHandler(
		service.NewReportReader(pool),
		nil,
		artifacts,
		log,
	)

	fixture.queue = runqueue.New(pool, 2, queueSize, time.Minute, time.Minute)

	snapshot := snapshots(pool)

	deps.Sources = snapshot.Connections
	deps.EditorContracts = handlers.NewEditorContractsHandler(
		sqlcgen.New(pool),
		log,
	)
	fixture.admission = service.NewRunAdmission(
		pool,
		fixture.queue,
		func() bool {
			return fixture.ready
		},
		snapshot,
		log,
	)
	deps.Runs = handlers.NewRunsHandler(
		fixture.admission,
		store.NewRunStore(pool, 0),
		artifacts,
		log,
	)
	fixture.mux = http2.New(
		&http2.Config{MaxBodyBytes: 4096},
		&web.Config{Enabled: true},
		nil,
		deps,
		log,
	).Router().
		Mux()

	return fixture
}

func (f *webRunFixture) account(t *testing.T, role string) (uuid.UUID, string) {
	t.Helper()

	id := uuid.New()
	login := "test-" + id.String()
	_, err := f.pool.Exec(t.Context(), `
		insert into accounts(id,login,display_name,source,role,password_hash)
		values ($1,$2,'test','local',$3,'unused')
	`, id, login, role)
	require.NoError(t, err)

	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: id, Login: login, Method: audit.MethodSession},
	)
	token, err := f.sessions.CreateToken(ctx, id, "test", 1)
	require.NoError(t, err)

	return id, token.Token
}

func (f *webRunFixture) report(
	t *testing.T,
	format string,
	active, archived bool,
) uuid.UUID {
	t.Helper()

	id := uuid.New()
	raw := fmt.Sprintf(`{"schema_version":2,"title":"Report","nodes":[
		{"id":"out","component":"snk.report","properties":{"formats":[%q]}}]}`, format)
	_, err := f.pool.Exec(t.Context(), `
		insert into reports (id,name,dsl,active,archived,everyone_mask)
		values ($1,$2,$3,$4,$5,7)
	`, id, id.String(), raw, active, archived)
	require.NoError(t, err)

	return id
}

func (f *webRunFixture) request(
	t *testing.T,
	id uuid.UUID,
	token, key, body string,
	status int,
	code string,
) *httptest.ResponseRecorder {
	t.Helper()

	return f.postRun(
		t,
		"/api/v1/reports/"+id.String()+"/runs",
		token,
		key,
		body,
		status,
		code,
	)
}

func (f *webRunFixture) postRun(
	t *testing.T, path, token, key, body string, status int, code string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		path,
		strings.NewReader(body),
	)
	req.Header.Set(httplib.ContentType, "application/json")

	if token != "" {
		req.Header.Set(httplib.Authorization, "Bearer "+token)
	}

	if key != "" {
		req.Header.Set(httplib.IdempotencyKey, key)
	}

	response := httptest.NewRecorder()
	f.mux.ServeHTTP(response, req)
	require.Equal(t, status, response.Code, response.Body.String())

	if code != "" {
		require.Contains(t, response.Body.String(), `"error":"`+code+`"`)
	}

	return response
}

func acceptedRunID(
	t *testing.T,
	response *httptest.ResponseRecorder,
) uuid.UUID {
	t.Helper()

	var body struct {
		RunID     uuid.UUID `json:"run_id"`
		StatusURL string    `json:"status_url"`
	}

	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEqual(t, uuid.Nil, body.RunID)
	require.Equal(t, response.Header().Get(httplib.Location), body.StatusURL)

	return body.RunID
}

func checkQueuedRun(
	t *testing.T,
	pool *pgxpool.Pool,
	id uuid.UUID,
	expectedKind string,
	fileOnly bool,
	chatID *int64,
) {
	t.Helper()

	var (
		raw  []byte
		kind string
	)

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select kind, snapshot from runs where id=$1", id).
			Scan(&kind, &raw),
	)

	var snapshot runqueue.Snapshot

	require.NoError(t, json.Unmarshal(raw, &snapshot))
	require.Equal(t, expectedKind, kind)
	require.Equal(t, fileOnly, snapshot.FileOnly)
	require.Equal(t, chatID, snapshot.TelegramChat)

	if chatID == nil {
		require.Empty(t, snapshot.Recipients)
	} else {
		require.Len(t, snapshot.Recipients, 1)
		require.Equal(t, *chatID, snapshot.Recipients[0].Chat.ChatID)
	}
}
