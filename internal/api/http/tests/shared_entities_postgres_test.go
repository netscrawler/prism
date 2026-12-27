package tests

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/shareddelivery"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const (
	testMigrations = "../../../../migrations/init.sql"
)

type sharedEntityFixture struct {
	headers http.Header
	pool    *pgxpool.Pool
	mux     *http.ServeMux
	actor   auth.Principal
	bot     *forumStub
}

func newSharedEntityFixture(t *testing.T) sharedEntityFixture {
	t.Helper()

	pool := testpostgres.NewPool(t, testMigrations)
	id := uuid.New()
	_, err := pool.Exec(t.Context(), `
		insert into accounts (id, login, display_name, source, role, permissions, password_hash)
		values ($1, 'editor', 'Editor', 'local', 'editor', array['manage_delivery'], 'unused')
	`, id)
	require.NoError(t, err)

	mux := httplib.NewRouter()
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	bot := &forumStub{}
	http2.RegisterSharedEntityRoutes(
		common.NewPermRouter(mux),
		handlers.NewSharedEntitiesHandler(
			shareddelivery.NewStore(
				pool,
			),
			4096,
			slog.New(slog.DiscardHandler),
			loc, bot,
		),
	)

	return sharedEntityFixture{
		pool: pool,
		mux:  mux.Mux(),
		actor: auth.Principal{
			AccountID: id,
			Login:     "editor",
			Role:      auth.RoleEditor,
			Method:    audit.MethodToken,
			Permissions: auth.EffectivePermissions(
				auth.RoleEditor,
				[]string{string(auth.PermManageDelivery)},
			),
		},
		bot: bot,
	}
}

func (f sharedEntityFixture) call(
	t *testing.T,
	method, path, body, etag string,
	status int,
) *httptest.ResponseRecorder {
	t.Helper()

	rec := f.request(t.Context(), method, path, body, etag)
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

func (f sharedEntityFixture) request(
	ctx context.Context,
	method, path, body, etag string,
) *httptest.ResponseRecorder {
	ctx = auth.WithPrincipal(ctx, f.actor)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{
			ID:     f.actor.AccountID,
			Login:  f.actor.Login,
			Method: f.actor.Method,
		},
	)

	req := httptest.NewRequestWithContext(
		ctx,
		method,
		path,
		strings.NewReader(body),
	)
	maps.Copy(req.Header, f.headers)

	req.Header.Set(httplib.ContentType, "application/json")

	if strings.HasSuffix(path, "/topics") && etag != "" {
		req.Header.Set(httplib.IdempotencyKey, etag)
	} else if etag != "" {
		req.Header.Set(httplib.IfMatch, etag)
	}

	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)

	return rec
}

func TestPostgresSharedEntitiesProtectRecipientOfConcurrentAlertRule(
	t *testing.T,
) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	recipient := f.call(
		t,
		http.MethodPost,
		"/recipients",
		`{"name":"inbox","type":"email","email":{"dest":["ops@example.test"],"subject":"Alert"}}`,
		"",
		http.StatusCreated,
	)
	path, etag := recipient.Header().
		Get(httplib.Location),
		recipient.Header().
			Get(httplib.HeaderETag)
	recipientID := strings.TrimPrefix(path, "/recipients/")
	ruleID := uuid.New()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	write, err := f.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = write.Rollback(ctx) }()

	_, err = write.Exec(ctx, `
		insert into alert_rules (id, name, enabled, scope_kind, events, recipient_id)
		select $1, 'disabled rule', false, 'all', array['failed'], id
		from recipients where public_id = $2
	`, ruleID, recipientID)
	require.NoError(t, err)

	done := make(chan *httptest.ResponseRecorder, 1)

	go func() { done <- f.request(ctx, http.MethodDelete, path, "", etag) }()

	require.Eventually(t, func() bool {
		var blocked bool

		queryErr := f.pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
				and wait_event_type = 'Lock' and query like '-- name: LockRecipient%'
		)`).Scan(&blocked)

		return queryErr == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, write.Commit(ctx))

	blocked := <-done
	require.Equal(t, http.StatusConflict, blocked.Code, blocked.Body.String())

	var conflict httplib.HTTPError

	require.NoError(t, json.Unmarshal(blocked.Body.Bytes(), &conflict))
	require.Equal(t, "resource_in_use", conflict.Kind)
	require.Empty(t, conflict.Dependencies)
	require.True(t, conflict.Truncated)

	detail := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.Contains(t, detail.Body.String(), `"incomplete":true`)

	for _, response := range []*httptest.ResponseRecorder{blocked, detail} {
		require.NotContains(t, response.Body.String(), ruleID.String())
		require.NotContains(t, response.Body.String(), "disabled rule")
	}

	_, err = f.pool.Exec(
		ctx,
		"delete from recipients where public_id = $1",
		recipientID,
	)

	var fk *pgconn.PgError

	require.ErrorAs(t, err, &fk)
	require.Contains(t, []string{"23503", "23001"}, fk.Code)
	require.Equal(t, "alert_rules_recipient_id_fkey", fk.ConstraintName)

	_, err = f.pool.Exec(ctx, "delete from alert_rules where id = $1", ruleID)
	require.NoError(t, err)
	f.call(t, http.MethodDelete, path, "", etag, http.StatusNoContent)
}

func TestPostgresSharedEntityDeleteProtectsRecipientInSnapshot(t *testing.T) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	created := f.call(
		t,
		http.MethodPost,
		"/recipients",
		`{"name":"inbox","type":"email","email":{"dest":["ops@example.test"],"subject":"Report"}}`,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	etag := created.Header().Get(httplib.HeaderETag)
	recipientID := strings.TrimPrefix(path, "/recipients/")
	reportID := uuid.New()
	ctx := auth.WithPrincipal(t.Context(), f.actor)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{
			ID:     f.actor.AccountID,
			Login:  f.actor.Login,
			Method: f.actor.Method,
		},
	)

	_, err := f.pool.Exec(ctx, `
		insert into reports (id, name, dsl, active, everyone_mask) values ($1, 'source', $2, true, 7)
	`, reportID, `{"schema_version":2,"title":"Source","nodes":[
		{"id":"out","component":"snk.report","properties":{"formats":["csv"]}}]}`)
	require.NoError(t, err)

	_, err = f.pool.Exec(ctx, `
		insert into report_recipients (report_id, recipient_id)
		select $1, id from recipients where public_id = $2
	`, reportID, recipientID)
	require.NoError(t, err)

	queue := runqueue.New(f.pool, 1, 1, time.Minute, time.Minute)
	admission := service.NewRunAdmission(
		f.pool,
		queue,
		func() bool { return true },
		store.RunSnapshots{},
		slog.New(slog.DiscardHandler),
	)
	summary, err := admission.DeliveryVersion(ctx, reportID)
	require.NoError(t, err)

	request := runqueue.RunRequest{
		ReportID:        reportID,
		ReportRevision:  1,
		Mode:            "manual",
		Confirm:         true,
		DeliveryVersion: summary.Version,
	}

	const key = "pending-recipient-run"

	_, err = admission.EnqueueWeb(ctx, key, request)
	require.ErrorIs(t, err, store.ErrRunDeliveryUnavailable)

	_, err = f.pool.Exec(
		ctx,
		`insert into integration_settings(channel,active) values ('smtp','{"enabled":true}')`,
	)
	require.NoError(t, err)

	runID, err := admission.EnqueueWeb(ctx, key, request)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		ctx,
		"delete from report_recipients where report_id = $1",
		reportID,
	)
	require.NoError(t, err)

	read := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.Contains(t, read.Body.String(), `"reports":[]`)
	require.Contains(t, read.Body.String(), `"run_ids":["`+runID.String()+`"]`)

	const expected = `"dependencies":[{"type":"run","id":"`

	for _, state := range []string{"queued", "running"} {
		_, err = f.pool.Exec(
			ctx,
			"update runs set state = $1 where id = $2",
			state,
			runID,
		)
		require.NoError(t, err)

		blocked := f.call(
			t,
			http.MethodDelete,
			path,
			"",
			etag,
			http.StatusConflict,
		)
		require.Contains(t, blocked.Body.String(), "resource_in_use")
		require.Contains(
			t,
			blocked.Body.String(),
			expected+runID.String()+`"}]`,
		)
	}

	_, err = f.pool.Exec(
		ctx,
		"update runs set state = 'succeeded' where id = $1",
		runID,
	)
	require.NoError(t, err)
	f.call(t, http.MethodDelete, path, "", etag, http.StatusNoContent)
}

func TestPostgresSharedEntitiesProtectChatsAndArchivedReports(t *testing.T) {
	t.Parallel()

	const (
		chatTG  = `{"chat_id":"100","channel":"tg","active":true}`
		chatMax = `{"chat_id":"100","channel":"max","active":true}`
	)

	f := newSharedEntityFixture(t)
	f.call(
		t,
		http.MethodPost,
		"/chats",
		chatTG,
		"",
		http.StatusMethodNotAllowed,
	)

	chatPublicID, maxID := uuid.NewString(), uuid.NewString()
	_, err := f.pool.Exec(t.Context(), `
		insert into chats (public_id, chat_id, ch_type, type, is_active)
		values ($1, 100, 'tg', 'group', true), ($2, 100, 'max', 'legacy', true)
	`, chatPublicID, maxID)
	require.NoError(t, err)

	f.assignChats(t)

	chatPath := "/chats/" + chatPublicID
	maxPath := "/chats/" + maxID
	maxChat := f.call(t, http.MethodGet, maxPath, "", "", http.StatusOK)
	tg := f.call(t, http.MethodGet, chatPath, "", "", http.StatusOK)
	etag := tg.Header().Get(httplib.HeaderETag)
	require.Contains(t, tg.Body.String(), `"membership":"unknown"`)
	require.Contains(t, tg.Body.String(), `"active":true`)

	list := f.call(t, http.MethodGet, "/chats", "", "", http.StatusOK)
	require.Equal(
		t,
		2,
		strings.Count(list.Body.String(), `"membership":"unknown"`),
	)
	f.call(
		t,
		http.MethodPut,
		chatPath,
		chatTG,
		"",
		http.StatusPreconditionRequired,
	)
	f.call(
		t,
		http.MethodPut,
		chatPath,
		strings.Replace(chatTG, "}", `,"membership":"member"}`, 1),
		etag,
		http.StatusBadRequest,
	)

	// @B07 № 095. Платформа определяет тип, в том числе неизвестный кабинету.
	for _, value := range []string{`"просто текст"`, "null"} {
		f.call(
			t,
			http.MethodPut,
			chatPath,
			strings.Replace(
				chatTG,
				"}",
				`,"title":"Новое","type":`+value+"}",
				1,
			),
			etag,
			http.StatusBadRequest,
		)
	}

	for _, tc := range []struct{ field, body string }{
		{"/chat_id", `{"name":"wrong-channel","type":"max","chat_id":"` + chatPublicID +
			`","need_delete_after_end_of_day":false}`},
		{"/email/dest", `{"name":"inbox","type":"email","email":{"dest":[],"subject":"Report"}}`},
		{"/remote_path", `{"name":"share","type":"smb"}`},
	} {
		rec := f.call(
			t,
			http.MethodPost,
			"/recipients",
			tc.body,
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, rec.Body.String(), `"path":"`+tc.field+`"`)
	}

	_, err = f.pool.Exec(
		t.Context(),
		`insert into telegram_topics(chat_id,thread_id,name)
        select id,8,'Смена' from chats where public_id=$1`,
		chatPublicID,
	)
	require.NoError(t, err)

	// Multiple recipients link directly to the chat and share one archived report.
	archived := uuid.New()

	_, err = f.pool.Exec(t.Context(), `
		insert into reports (id, name, dsl, archived, everyone_mask) values ($1, 'archived', '{}', true, 5)
	`, archived)
	require.NoError(t, err)

	for _, name := range []string{"first", "second"} {
		body := `{"name":"` + name + `","type":"tg","chat_id":"` + chatPublicID +
			`","thread_id":8,"need_delete_after_end_of_day":false}`
		recipient := f.call(
			t,
			http.MethodPost,
			"/recipients",
			body,
			"",
			http.StatusCreated,
		)
		recipientID := strings.TrimPrefix(
			recipient.Header().Get(httplib.Location),
			"/recipients/",
		)

		_, err = f.pool.Exec(t.Context(), `
			insert into report_recipients (report_id, recipient_id)
			select $1, id from recipients where public_id = $2
		`, archived, recipientID)
		require.NoError(t, err)

		f.call(
			t,
			http.MethodDelete,
			"/recipients/"+recipientID,
			"",
			recipient.Header().Get(httplib.HeaderETag),
			http.StatusConflict,
		)
	}

	targets, err := sqlcgen.New(f.pool).
		ListRecipientsByReportID(t.Context(), sqlcgen.ListRecipientsByReportIDParams{ReportID: pgtype.UUID{Bytes: archived, Valid: true}})
	require.NoError(t, err)
	require.Len(t, targets, 2)

	for _, target := range targets {
		require.Equal(t, new(int64(100)), target.ChatID)
		require.Equal(t, new(int32(8)), target.ThreadID)
	}

	read := f.call(t, http.MethodGet, chatPath, "", "", http.StatusOK)

	var detail struct {
		Usage shareddelivery.Usage `json:"usages"`
	}

	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &detail))
	require.Equal(
		t,
		[]shareddelivery.Report{
			{ID: archived, Name: "archived", Archived: true},
		},
		detail.Usage.Reports,
	)
	require.Len(t, *detail.Usage.Recipients, 2)

	badUpdate := f.call(
		t,
		http.MethodPut,
		chatPath,
		chatMax,
		etag,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, badUpdate.Body.String(), `"path":"/channel"`)

	blocked := f.call(
		t,
		http.MethodDelete,
		chatPath,
		"",
		etag,
		http.StatusConflict,
	)
	require.Contains(t, blocked.Body.String(), `"error":"resource_in_use"`)
	require.Contains(t, blocked.Body.String(), archived.String())

	read = f.call(t, http.MethodGet, chatPath, "", "", http.StatusOK)
	require.JSONEq(t, removeUsage(t, tg), removeUsage(t, read))
	require.Equal(t, etag, read.Header().Get(httplib.HeaderETag))

	maxETag := maxChat.Header().Get(httplib.HeaderETag)
	updated := f.call(
		t,
		http.MethodPut,
		maxPath,
		strings.Replace(chatMax, "true", "false", 1),
		maxETag,
		http.StatusOK,
	)
	require.Contains(t, updated.Body.String(), `"type":"legacy"`)
	require.Contains(t, updated.Body.String(), `"membership":"unknown"`)
	require.NotEqual(t, maxETag, updated.Header().Get(httplib.HeaderETag))
	f.call(t, http.MethodPut, maxPath, chatMax, maxETag, http.StatusConflict)

	chatStore := shareddelivery.NewStore(f.pool)
	event := shareddelivery.ChatEvent{
		ChatID:     100,
		Channel:    "max",
		Type:       "chat",
		Membership: "member",
		Timestamp:  200,
	}
	require.NoError(t, chatStore.ApplyChatEvent(t.Context(), event))

	event.Timestamp, event.Type = 100, "stale"
	require.NoError(t, chatStore.ApplyChatEvent(t.Context(), event))

	fresh := f.call(t, http.MethodGet, maxPath, "", "", http.StatusOK)
	require.Contains(t, fresh.Body.String(), `"type":"chat"`)
	require.NotEqual(
		t,
		updated.Header().Get(httplib.HeaderETag),
		fresh.Header().Get(httplib.HeaderETag),
	)

	f.call(
		t,
		http.MethodDelete,
		maxPath,
		"",
		fresh.Header().Get(httplib.HeaderETag),
		http.StatusNoContent,
	)
}

func removeUsage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var body map[string]json.RawMessage

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	delete(body, "usages")

	data, err := json.Marshal(body)
	require.NoError(t, err)

	return string(data)
}

func TestPostgresSharedEntitiesValidateTemplatesAndStoreKnownFields(
	t *testing.T,
) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	for _, tc := range []struct{ subject, body, path string }{
		{"{{ unrecognized }}", "body", "/email/subject"},
		{"Subject", "{{", "/email/body"},
		{"{{ env \\\"PATH\\\" }}", "body", "/email/subject"},
	} {
		raw := `{"name":"mail","type":"email","email":{"dest":["ops@example.test"],"subject":"` +
			tc.subject + `","body":"` + tc.body + `"}}`
		response := f.call(
			t,
			http.MethodPost,
			"/recipients",
			raw,
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, response.Body.String(), tc.path)
	}

	// Fail deliberately if evaluated by the writer; compilation accepts the template.
	const valid = `{"name":"mail","type":"email","email":{"dest":["ops@example.test"],"subject":"{{ .MissingField }}","body":"body"}}`

	created := f.call(
		t,
		http.MethodPost,
		"/recipients",
		valid,
		"",
		http.StatusCreated,
	)
	id := created.Header().Get(httplib.Location)

	_, err := f.pool.Exec(
		t.Context(),
		`update recipients set config = '{"legacy":"private"}' where name = 'mail'`,
	)
	require.NoError(t, err)

	read := f.call(t, http.MethodGet, id, "", "", http.StatusOK)
	require.NotContains(t, read.Body.String(), "legacy")

	updated := f.call(
		t,
		http.MethodPut,
		id,
		valid,
		read.Header().Get(httplib.HeaderETag),
		http.StatusOK,
	)

	var n int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from email_templates").
			Scan(&n),
	)
	require.Equal(t, 1, n)

	f.call(
		t,
		http.MethodDelete,
		id,
		"",
		updated.Header().Get(httplib.HeaderETag),
		http.StatusNoContent,
	)
	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from email_templates").
			Scan(&n),
	)
	require.Zero(t, n)
}

func TestPostgresSharedEntitiesCronRevisionAuditAndPermissions(t *testing.T) {
	t.Parallel()

	const (
		before = `{"name":"daily","cron":"0 9 * * *","enabled":false}`
		after  = `{"name":"daily","cron":"0 10 * * *","enabled":true}`
	)

	f := newSharedEntityFixture(t)
	created := f.call(
		t,
		http.MethodPost,
		"/crons",
		before,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	etag := created.Header().Get(httplib.HeaderETag)

	var response map[string]json.RawMessage

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &response))
	require.JSONEq(
		t,
		`{"desired_revision":2,"applied_revision":0,"state":"pending"}`,
		string(response["scheduler"]),
	)

	archived := uuid.New()
	_, err := f.pool.Exec(t.Context(), `
		insert into reports (id, name, dsl, archived, everyone_mask) values ($1, 'archived', '{}', true, 5)
	`, archived)
	require.NoError(t, err)

	_, err = f.pool.Exec(t.Context(), `
		insert into report_crons (report_id, cron_id)
		select $1, id from crons where public_id = $2
	`, archived, strings.TrimPrefix(path, "/crons/"))
	require.NoError(t, err)

	f.call(t, http.MethodPut, path, after, "", http.StatusPreconditionRequired)

	updated := f.call(t, http.MethodPut, path, after, etag, http.StatusOK)
	require.Contains(t, updated.Body.String(), archived.String())
	require.NoError(t, json.Unmarshal(updated.Body.Bytes(), &response))
	require.JSONEq(
		t,
		`{"desired_revision":3,"applied_revision":0,"state":"pending"}`,
		string(response["scheduler"]),
	)
	f.call(t, http.MethodPut, path, before, etag, http.StatusConflict)
	f.call(
		t,
		http.MethodDelete,
		path,
		"",
		updated.Header().Get(httplib.HeaderETag),
		http.StatusConflict,
	)

	read := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

	response = nil
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &response))
	require.JSONEq(
		t,
		`{"desired_revision":3,"applied_revision":0,"state":"pending"}`,
		string(response["scheduler"]),
	)

	var oldCron, newCron, affected string

	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select details->'before'->>'cron', details->'after'->>'cron', details->'affected_reports'->0->>'id'
		from audit_events where action = 'cron.update'
	`).Scan(&oldCron, &newCron, &affected))
	require.Equal(t, "0 9 * * *", oldCron)
	require.Equal(t, "0 10 * * *", newCron)
	require.Equal(t, archived.String(), affected)

	page := f.call(
		t,
		http.MethodGet,
		"/crons?q=DAILY&offset=1&limit=1",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[],"total":1}`, page.Body.String())

	// The outer middleware still sees the grant from authentication.
	_, err = f.pool.Exec(
		t.Context(),
		"update accounts set permissions = '{}' where login = 'editor'",
	)
	require.NoError(t, err)
	f.call(t, http.MethodPut, path, before, etag, http.StatusForbidden)
}

func TestPostgresSystemCronIsHidden(t *testing.T) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	makeRuleAdmin(t, &f)

	var id uuid.UUID

	require.NoError(t, f.pool.QueryRow(t.Context(),
		"select public_id from crons where event_type=1",
	).Scan(&id))

	for _, path := range []string{"/crons", "/crons?purpose=use"} {
		page := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
		require.JSONEq(t, `{"items":[],"total":0}`, page.Body.String())
	}

	path := "/crons/" + id.String()
	for _, target := range []string{path, path + "/access"} {
		f.call(t, http.MethodGet, target, "", "", http.StatusNotFound)
		f.call(t, http.MethodPut, target, "", "", http.StatusNotFound)
	}

	f.call(t, http.MethodDelete, path, "", "", http.StatusNotFound)

	conflict := f.call(t, http.MethodPost, "/crons",
		`{"name":"Очистка сообщений","cron":"0 9 * * *","enabled":false}`,
		"", http.StatusUnprocessableEntity,
	)
	require.Contains(t, conflict.Body.String(), `"path":"/name"`)

	names, err := sqlcgen.New(f.pool).GetEditorDictionaryNames(
		t.Context(), pgtype.UUID{Bytes: f.actor.AccountID, Valid: true},
	)
	require.NoError(t, err)
	require.Empty(t, names.Crons)
}

func TestPostgresCronRejectsEventType(t *testing.T) {
	t.Parallel()

	f := newSharedEntityFixture(t)

	const body = `{"name":"daily","cron":"0 9 * * *","enabled":true}`

	created := f.call(
		t,
		http.MethodPost,
		"/crons",
		body,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)

	for _, value := range []string{"0", "1", "null"} {
		old := strings.TrimSuffix(body, "}") + `,"event_type":` + value + "}"
		post := f.call(
			t,
			http.MethodPost,
			"/crons",
			old,
			"",
			http.StatusBadRequest,
		)
		put := f.call(t, http.MethodPut, path, old, tag, http.StatusBadRequest)
		require.Contains(t, post.Body.String(), `"error":"unknown_field"`)
		require.Contains(t, put.Body.String(), `"error":"unknown_field"`)
	}

	require.Equal(
		t,
		tag,
		f.call(t, http.MethodGet, path, "", "", http.StatusOK).
			Header().
			Get(httplib.HeaderETag),
	)
}

func TestPostgresSharedEntitiesCronNextRuns(t *testing.T) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	f.call(t, http.MethodPost, "/crons",
		`{"name":"bad","cron":"@daily","enabled":true}`, "",
		http.StatusUnprocessableEntity,
	)

	created := f.call(
		t,
		http.MethodPost,
		"/crons",
		`{"name":"daily","cron":"0 9 * * *","enabled":false}`,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	got := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
	list := f.call(t, http.MethodGet, "/crons", "", "", http.StatusOK)

	type cronPreview struct {
		NextRuns []time.Time `json:"next_runs"`
	}

	for _, resp := range []*httptest.ResponseRecorder{created, got} {
		var entity cronPreview

		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &entity))
		assertCronNextRuns(t, entity.NextRuns, 6)
	}

	var page httplib.List[cronPreview]

	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	assertCronNextRuns(t, page.Items[0].NextRuns, 6)

	updated := f.call(t, http.MethodPut, path,
		`{"name":"daily","cron":"0 10 * * *","enabled":true}`,
		got.Header().Get(httplib.HeaderETag), http.StatusOK,
	)

	choices := f.call(
		t,
		http.MethodGet,
		"/crons?purpose=use",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, choices.Body.String(), `"name":"daily"`)

	for _, response := range []*httptest.ResponseRecorder{created, got, list, updated, choices} {
		require.NotContains(t, response.Body.String(), `"event_type"`)
	}

	var entity cronPreview

	require.NoError(t, json.Unmarshal(updated.Body.Bytes(), &entity))
	assertCronNextRuns(t, entity.NextRuns, 7)

	_, err := f.pool.Exec(
		t.Context(),
		"update crons set cron = '@daily' where name = 'daily'",
	)
	require.NoError(t, err)

	legacy := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

	var fields map[string]json.RawMessage

	require.NoError(t, json.Unmarshal(legacy.Body.Bytes(), &fields))
	require.Equal(t, "[]", string(fields["next_runs"]))

	deleted := f.call(
		t,
		http.MethodDelete,
		path,
		"",
		legacy.Header().Get(httplib.HeaderETag),
		http.StatusNoContent,
	)
	require.Empty(t, deleted.Body.String())
	require.Equal(
		t,
		"4",
		deleted.Header().Get(httplib.XSchedulerDesiredRevision),
	)
	require.Equal(
		t,
		"0",
		deleted.Header().Get(httplib.XSchedulerAppliedRevision),
	)
}

func assertCronNextRuns(t *testing.T, runs []time.Time, hour int) {
	t.Helper()

	require.Len(t, runs, 5)

	for i, run := range runs {
		require.Equal(t, "UTC", run.Location().String())
		require.Equal(t, hour, run.Hour())
		require.Zero(t, run.Minute())

		if i > 0 {
			require.Equal(t, runs[i-1].AddDate(0, 0, 1), run)
		}
	}
}

func (f sharedEntityFixture) assignChats(t *testing.T) {
	t.Helper()

	_, err := f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=$1 where resource='chat'",
		f.actor.AccountID,
	)
	require.NoError(t, err)
}

func TestPostgresSharedObjectPermissions(t *testing.T) {
	t.Parallel()

	owner := newSharedEntityFixture(t)
	ctx := t.Context()
	other := owner

	other.actor.AccountID = uuid.New()

	_, err := owner.pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,permissions,password_hash)
 values ($1,'other','Other','local','editor',array['manage_delivery'],'unused')`,
		other.actor.AccountID,
	)
	require.NoError(t, err)

	grant := func(id string, mask int) {
		t.Helper()

		_, updateErr := owner.pool.Exec(
			ctx,
			"update delivery_access set everyone_mask=$2 where id=$1",
			id,
			mask,
		)
		require.NoError(t, updateErr)
	}

	const email = `{"name":"inbox","type":"email","email":{"dest":["ops@example.test"],"subject":"Alert"}}`

	created := owner.call(t, http.MethodPost, "/recipients", email, "", 201)
	path, tag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)
	id := strings.TrimPrefix(path, "/recipients/")

	var creator, assigned uuid.UUID

	require.NoError(
		t,
		owner.pool.QueryRow(ctx, "select creator_id,owner_id from delivery_access where id=$1", id).
			Scan(&creator, &assigned),
	)
	require.Equal(t, owner.actor.AccountID, creator)
	require.Equal(t, creator, assigned)
	grant(id, 2)

	for _, method := range []audit.Method{audit.MethodSession, audit.MethodToken} {
		other.actor.Method = method
		for _, verb := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			blocked := other.call(t, verb, path, "", "", 404)
			require.Empty(t, blocked.Header().Get(httplib.HeaderETag))
		}
	}

	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		other.call(
			t,
			http.MethodGet,
			"/recipients?limit=1",
			"",
			"",
			200,
		).Body.String(),
	)
	require.JSONEq(
		t,
		`{"items":[{"name":"inbox","type":"email","available":false,"delivery_issue":{"reason":"unavailable"},"id":"`+id+`","actions":{"view":false,"edit":false,"use":true,"manage":false}}],"total":1}`,
		other.call(
			t,
			http.MethodGet,
			"/recipients?purpose=use",
			"",
			"",
			200,
		).Body.String(),
	)
	grant(id, 5)
	other.call(t, http.MethodDelete, path, "", tag, 403)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		other.call(
			t,
			http.MethodGet,
			"/recipients?purpose=use",
			"",
			"",
			200,
		).Body.String(),
	)

	updated := other.call(t, http.MethodPut, path, email, tag, 200)

	grant(id, 1)
	other.call(t, http.MethodPut, path, email, tag, 403)
	require.Equal(
		t,
		updated.Header().Get(httplib.HeaderETag),
		owner.call(t, http.MethodGet, path, "", "", 200).
			Header().
			Get(httplib.HeaderETag),
	)

	chat := uuid.NewString()

	_, err = owner.pool.Exec(
		ctx,
		`insert into chats(public_id,chat_id,ch_type,type,title,membership,is_active)
 values ($1,-123456,'tg','group','Team','member',true)`,
		chat,
	)
	require.NoError(t, err)

	chatPath := "/chats/" + chat
	owner.call(t, http.MethodGet, chatPath, "", "", 404)
	owner.assignChats(t)
	grant(chat, 2)

	choice := other.call(t, http.MethodGet, "/chats?purpose=use", "", "", 200)
	require.Contains(t, choice.Body.String(), chat)
	require.NotContains(t, choice.Body.String(), "123456")
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		other.call(
			t,
			http.MethodGet,
			"/chats?purpose=use&q=123456",
			"",
			"",
			200,
		).Body.String(),
	)
	other.call(t, http.MethodGet, chatPath+"/topics", "", "", 404)
	other.call(
		t,
		http.MethodPost,
		chatPath+"/topics",
		`{"name":"X"}`,
		uuid.NewString(),
		404,
	)

	const prefix = `{"name":"private","type":"tg","need_delete_after_end_of_day":false,"chat_id":"`

	recipient := other.call(
		t,
		http.MethodPost,
		"/recipients",
		prefix+chat+`"}`,
		"",
		201,
	)
	ref := recipient.Header().Get(httplib.Location)
	details := owner.call(t, http.MethodGet, chatPath, "", "", 200)
	require.Contains(t, details.Body.String(), `"incomplete":true`)
	require.NotContains(t, details.Body.String(), "private")

	blocked := owner.call(
		t,
		http.MethodDelete,
		chatPath,
		"",
		details.Header().Get(httplib.HeaderETag),
		409,
	)
	require.NotContains(
		t,
		blocked.Body.String(),
		strings.TrimPrefix(ref, "/recipients/"),
	)

	_, err = owner.pool.Exec(
		ctx,
		"update recipients set thread_id=42 where name='private'",
	)
	require.NoError(t, err)

	saved := other.call(
		t,
		http.MethodPut,
		ref,
		prefix+chat+`"}`,
		recipient.Header().Get(httplib.HeaderETag),
		200,
	)
	require.NotContains(t, saved.Body.String(), "thread_id")
	grant(chat, 1)
	require.Contains(
		t,
		other.call(t, http.MethodGet, ref, "", "", 200).Body.String(),
		`"thread_id":42`,
	)
	other.call(
		t,
		http.MethodPost,
		chatPath+"/topics",
		`{"name":"X"}`,
		uuid.NewString(),
		403,
	)
	require.Zero(t, owner.bot.calls)
	other.call(
		t,
		http.MethodPut,
		ref,
		prefix+chat+`"}`,
		saved.Header().Get(httplib.HeaderETag),
		422,
	)
	grant(chat, 0)
	require.NotContains(
		t,
		other.call(t, http.MethodGet, ref, "", "", 200).Body.String(),
		chat,
	)
}

func TestPostgresSharedEntitiesCronPreview(t *testing.T) {
	t.Parallel()

	const preview = "/crons/preview"

	f := newSharedEntityFixture(t)
	created := f.call(
		t,
		http.MethodPost,
		"/crons",
		`{"name":"daily","cron":"0 9 * * *","enabled":false}`,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	_, err := f.pool.Exec(
		t.Context(),
		"update crons set cron='0 8 31 2 *' where name='daily'",
	)
	require.NoError(t, err)

	state := func() string {
		t.Helper()

		var data string

		require.NoError(t, f.pool.QueryRow(t.Context(), `
			select json_build_array((select json_agg(c order by id) from crons c),
				(select row_to_json(s) from scheduler_state s))::text`).Scan(&data))

		return data
	}
	before := state()

	for _, resp := range []*httptest.ResponseRecorder{
		f.call(t, http.MethodPost, preview, `{"cron":"0 8 31 2 *"}`, "", http.StatusUnprocessableEntity),
		f.call(t, http.MethodPost, "/crons", `{"name":"bad","cron":"0 8 31 2 *","enabled":false}`, "", http.StatusUnprocessableEntity),
		f.call(t, http.MethodPut, path, `{"name":"daily","cron":"0 8 31 2 *","enabled":true}`, created.Header().Get(httplib.HeaderETag), http.StatusUnprocessableEntity),
	} {
		require.Contains(t, resp.Body.String(), `"path":"/cron"`)
		require.Contains(t, resp.Body.String(), `"code":"impossible_date"`)
		require.Contains(t, resp.Body.String(), "день месяца или месяц")
	}

	f.call(
		t,
		http.MethodPost,
		preview,
		`{"cron":"@daily"}`,
		"",
		http.StatusUnprocessableEntity,
	)
	f.call(
		t,
		http.MethodPost,
		preview,
		`{"cron":"0 9 * * *","event_type":1}`,
		"",
		http.StatusBadRequest,
	)
	f.call(
		t,
		http.MethodPost,
		preview,
		`{"cron":"0 9 * * *","timezone":"UTC"}`,
		"",
		http.StatusBadRequest,
	)

	got := f.call(
		t,
		http.MethodPost,
		preview,
		`{"cron":"0 9 * * *"}`,
		"",
		http.StatusOK,
	)

	var result struct {
		NextRuns []time.Time `json:"next_runs"`
	}

	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &result))
	assertCronNextRuns(t, result.NextRuns, 6)
	require.Equal(t, before, state())
}
