package tests

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/testpostgres"
	"prism/internal/web"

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
	pool := testpostgres.NewPool(t, testMigrations)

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

	srv := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	)
	read := func(token, target string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodGet,
			path+target,
			http.NoBody,
		)
		if token != "" {
			req.Header.Set(httplib.Authorization, "Bearer "+token)
		}

		rec := httptest.NewRecorder()
		srv.Router().Mux().ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))

		return rec
	}

	get := func(token, query string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return read(token, "?"+query, status)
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
		ID         int64           `json:"id"`
		ActorIP    string          `json:"actor_ip"`
		ObjectKey  string          `json:"object_key"`
		ObjectName string          `json:"object_name"`
		Details    json.RawMessage `json:"details"`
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

	// Две пары с одинаковыми названиями и их перекрёстные комбинации.
	active, reportID, cronID := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role)
		values ($1,'anna','Анна','local','viewer')`,
		active,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into reports(id,name,dsl) values ($1,'sales','{"title":"Продажи"}')`,
		reportID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into crons(public_id,name,cron) values ($1,'Продажи','* * * * *')`,
		cronID,
	)
	require.NoError(t, err)

	end := time.Date(start.Year(), start.Month()-1, 1, 0, 0, 1, 0, time.UTC)
	begin := end.Add(-2 * time.Second)
	insert(
		begin.Add(-time.Microsecond),
		&actor,
		"report.update",
		"report",
		reportID.String(),
	)

	first := insert(begin, &actor, "report.update", "report", reportID.String())
	last := insert(
		end.Add(-time.Microsecond),
		&active,
		"cron.update",
		"cron",
		cronID.String(),
	)
	insert(end, &active, "cron.update", "cron", cronID.String())
	insert(begin, &active, "report.update", "report", cronID.String())
	insert(begin, &actor, "cron.update", "cron", reportID.String())

	_, err = pool.Exec(
		ctx,
		`insert into audit_events(created_at,actor_login,method,action,object_type,object_key,result)
		values ($1,'','system','cron.update','cron',$2,'success')`,
		begin,
		cronID.String(),
	)
	require.NoError(t, err)

	const optionsPath = "/filter-options"

	options := read(adminToken, optionsPath, http.StatusOK)
	validateOpenAPIResponse(t, "GET "+path+optionsPath, options)
	require.NotContains(t, options.Body.String(), "expired-audit")
	require.NotContains(t, options.Body.String(), detail)

	type actorOption struct {
		ID     string `json:"id"`
		Login  string `json:"login"`
		Name   string `json:"name"`
		Method string `json:"method"`
	}

	type objectOption struct {
		Type string `json:"type"`
		Key  string `json:"key"`
		Name string `json:"name"`
	}

	var choices struct {
		Actors  []actorOption  `json:"actors"`
		Objects []objectOption `json:"objects"`
		Actions []string       `json:"actions"`
		Types   []string       `json:"object_types"`
	}

	require.NoError(t, json.Unmarshal(options.Body.Bytes(), &choices))
	require.ElementsMatch(
		t,
		[]string{"report.update", "report.create", "cron.update"},
		choices.Actions,
	)
	require.ElementsMatch(
		t,
		[]string{"report", "script", "cron"},
		choices.Types,
	)
	require.Len(t, choices.Actors, 4)
	require.Contains(
		t,
		choices.Actors,
		actorOption{active.String(), "anna", "Анна", "session"},
	)
	require.Contains(
		t,
		choices.Actors,
		actorOption{actor.String(), "test", "", "session"},
	)
	require.Contains(t, choices.Actors, actorOption{"", "", "", "system"})
	require.Contains(
		t,
		choices.Objects,
		objectOption{"report", reportID.String(), "Продажи"},
	)
	require.Contains(
		t,
		choices.Objects,
		objectOption{"cron", cronID.String(), "Продажи"},
	)
	require.Contains(t, choices.Objects, objectOption{"script", report, ""})
	// Для Telegram ключ — ID, а при входе тот же текст может быть чужим логином.
	insert(start, &actor, "telegram_link.issue", "account", active.String())

	options = read(adminToken, optionsPath, http.StatusOK)
	require.NoError(t, json.Unmarshal(options.Body.Bytes(), &choices))
	require.Contains(
		t,
		choices.Objects,
		objectOption{"account", active.String(), "Анна"},
	)

	insert(start, &actor, "auth.login", "account", active.String())

	options = read(adminToken, optionsPath, http.StatusOK)
	require.NoError(t, json.Unmarshal(options.Body.Bytes(), &choices))
	require.Contains(
		t,
		choices.Objects,
		objectOption{"account", active.String(), ""},
	)
	require.NotContains(
		t,
		choices.Objects,
		objectOption{"account", active.String(), "Анна"},
	)

	read(editorToken, optionsPath, http.StatusForbidden)
	read("", optionsPath, http.StatusUnauthorized)
	read(adminToken, optionsPath+"?q=x", http.StatusBadRequest)

	period := url.Values{
		"from": {begin.Format(time.RFC3339)},
		"to":   {end.Format(time.RFC3339)},
	}
	multi := url.Values{
		"actor_id":    {active.String(), actor.String()},
		"action":      {"report.update", "cron.update", "report.update"},
		"object_type": {"report", "cron"},
		"object_ref": {
			`["report","` + reportID.String() + `"]`,
			`["cron","` + cronID.String() + `"]`,
		},
	}
	check := func(extra url.Values, total int, ids ...int64) {
		t.Helper()

		response := get(
			adminToken,
			period.Encode()+"&"+extra.Encode(),
			http.StatusOK,
		)
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		require.Equal(t, total, page.Total)

		if len(ids) > 0 {
			require.Len(t, page.Items, len(ids))

			for i, id := range ids {
				require.Equal(t, id, page.Items[i].ID)
			}
		}
	}
	check(url.Values{"actor_id": multi["actor_id"]}, 4)
	check(url.Values{"action": multi["action"]}, 5)
	check(url.Values{"object_type": multi["object_type"]}, 5)
	check(url.Values{"object_ref": multi["object_ref"]}, 3)
	check(url.Values{"actor_ref": {`["system",""]`}}, 1)
	check(
		url.Values{
			"actor_id":  {actor.String()},
			"actor_ref": {`["system",""]`},
		},
		3,
	)
	check(multi, 2, last, first)
	multi.Set("offset", "1")
	multi.Set("limit", "1")
	check(multi, 2, first)
	multi.Del("offset")

	multi["object_ref"] = multi["object_ref"][:1]
	check(multi, 1, first)

	// A07 № 088. Один UUID у расписания и подключения, имя меняется только у подключения.
	key := reportID.String()

	_, err = pool.Exec(
		ctx,
		`insert into connections(id,name,kind,properties,updated_by_login)
		values ($1,'DemoHTTP','http','{}','admin')`,
		reportID,
	)
	require.NoError(t, err)

	for _, k := range []string{key, "", "invalid"} {
		insert(start, &actor, "connection.test", "connection", k)
	}

	checkName := func(kind, objectKey, name string) {
		t.Helper()

		ref := `["` + kind + `","` + objectKey + `"]`
		response := get(
			adminToken,
			"object_ref="+url.QueryEscape(ref),
			http.StatusOK,
		)
		validateOpenAPIResponse(t, "GET "+path, response)

		var result httplib.List[event]

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.Equal(t, 1, result.Total)
		require.Len(t, result.Items, 1)
		require.Equal(t, objectKey, result.Items[0].ObjectKey)
		require.Equal(t, name, result.Items[0].ObjectName)

		if name == "" {
			require.NotContains(t, response.Body.String(), "object_name")
		}

		if kind == "connection" {
			response = read(adminToken, optionsPath, http.StatusOK)
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &choices))
			require.Contains(
				t,
				choices.Objects,
				objectOption{kind, objectKey, name},
			)
		}
	}
	checkName("connection", key, "DemoHTTP")
	checkName("connection", "", "")
	checkName("connection", "invalid", "")
	checkName("cron", key, "")

	_, err = pool.Exec(
		ctx,
		`update connections set name='Renamed' where id=$1`,
		reportID,
	)
	require.NoError(t, err)
	checkName("connection", key, "Renamed")

	_, err = pool.Exec(
		ctx,
		`update source_access set retired=true where id=$1`,
		reportID,
	)
	require.NoError(t, err)
	checkName("connection", key, "")

	_, err = pool.Exec(ctx, `delete from connections where id=$1`, reportID)
	require.NoError(t, err)
	checkName("connection", key, "")

	get(editorToken, filters, http.StatusForbidden)
	get("", filters, http.StatusUnauthorized)
	require.NotContains(t, logOutput.String(), report)
	require.NotContains(t, logOutput.String(), detail)
	require.NotContains(t, logOutput.String(), adminToken)
}
