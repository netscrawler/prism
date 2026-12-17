package http

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/testpostgres"
	"support_bot/internal/web"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresAudit(t *testing.T) {
	t.Parallel()

	const (
		path        = "/api/v1/audit"
		adminToken  = "api_audit-test-admin"
		editorToken = "api_audit-test-editor"
		detail      = "audit-detail-test-marker"
		report      = "historical-report-key"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")

	for role, token := range map[string]string{
		auth.RoleAdmin:  adminToken,
		auth.RoleEditor: editorToken,
	} {
		account := uuid.New()

		_, err := pool.Exec(ctx, `
			insert into accounts (id, login, source, role, password_hash)
			values ($1, $2, 'local', $2, 'unused')`, account, role)
		require.NoError(t, err)

		_, err = pool.Exec(ctx, `
			insert into api_tokens (id, account_id, name, token_hash, prefix, created_at, expires_at, last_used_at)
			values ($1, $2, 'audit', $3, 'api_audit', now(), now() + interval '1 hour', now())`,
			uuid.New(), account, auth.HashToken(token))
		require.NoError(t, err)
	}

	actor := uuid.New()
	start := time.Now().UTC().Truncate(time.Second)

	insert := func(at time.Time, who *uuid.UUID, action, kind, key string) int64 {
		t.Helper()

		var id int64

		err := pool.QueryRow(ctx, `
			insert into audit_events (created_at, actor_id, actor_login, actor_ip, method, action,
			                          object_type, object_key, result, details, request_id)
			values ($1, $2, 'test', '2001:db8::1', 'session', $3, $4, $5, 'success',
			        jsonb_build_object('example', $6::text), 'test-request-id')
			returning id`, at, who, action, kind, key, detail).Scan(&id)
		require.NoError(t, err)

		return id
	}

	insert(
		start.Add(-time.Microsecond),
		&actor,
		"report.update",
		"report",
		report,
	)

	old := insert(start, &actor, "report.update", "report", report)
	tied := insert(
		start.Add(time.Second),
		&actor,
		"report.update",
		"report",
		report,
	)
	newer := insert(
		start.Add(time.Second),
		&actor,
		"report.update",
		"report",
		report,
	)
	insert(start.Add(2*time.Second), &actor, "report.update", "report", report)
	insert(start, &actor, "report.create", "report", report)
	insert(start, nil, "report.update", "report", report)
	insert(start, &actor, "report.update", "report", "other")
	insert(start, &actor, "report.update", "script", report)
	insert(
		start.AddDate(-2, 0, 0),
		&actor,
		"report.update",
		"report",
		"expired-audit",
	)

	var logOutput bytes.Buffer

	log := slog.New(slog.NewJSONHandler(&logOutput, nil))
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.Audit = handlers.NewAuditHandler(sqlcgen.New(pool), 0, log)

	srv := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	)
	get := func(token, query string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodGet,
			path+"?"+query,
			http.NoBody,
		)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		rec := httptest.NewRecorder()
		srv.Router().Mux().ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

		return rec
	}

	expired := get(adminToken, "object_id=expired-audit", http.StatusOK)
	require.JSONEq(t, `{"items":[],"total":0}`, expired.Body.String())

	filters := url.Values{
		"actor_id":    {actor.String()},
		"action":      {"report.update"},
		"object_type": {"report"},
		"object_id":   {report},
		"from":        {start.Format(time.RFC3339)},
		"to":          {start.Add(2 * time.Second).Format(time.RFC3339)},
	}.Encode()

	type event struct {
		ID        int64           `json:"id"`
		ActorIP   string          `json:"actor_ip"`
		ObjectKey string          `json:"object_key"`
		Details   json.RawMessage `json:"details"`
	}

	rec := get(adminToken, filters, http.StatusOK)
	validateOpenAPIResponse(t, "GET "+path, rec)

	var page httplib.List[event]

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 3)
	require.Equal(
		t,
		[]int64{newer, tied, old},
		[]int64{page.Items[0].ID, page.Items[1].ID, page.Items[2].ID},
	)
	require.Equal(t, "2001:db8::1", page.Items[0].ActorIP)
	require.Equal(t, report, page.Items[0].ObjectKey)
	require.JSONEq(t, `{"example":"`+detail+`"}`, string(page.Items[0].Details))

	rec = get(adminToken, filters+"&limit=1&offset=1", http.StatusOK)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, tied, page.Items[0].ID)

	require.JSONEq(
		t,
		`{"items":[],"total":3}`,
		get(adminToken, filters+"&offset=3", http.StatusOK).Body.String(),
	)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(adminToken, "object_id=missing", http.StatusOK).Body.String(),
	)
	get(editorToken, filters, http.StatusForbidden)
	get("", filters, http.StatusUnauthorized)
	require.NotContains(t, logOutput.String(), report)
	require.NotContains(t, logOutput.String(), detail)
	require.NotContains(t, logOutput.String(), adminToken)
}
