package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func (f sharedEntityFixture) createHTTPConnection(
	t *testing.T,
	payload string,
) (string, string, *httptest.ResponseRecorder) {
	t.Helper()

	rec := f.call(
		t,
		http.MethodPost,
		"/connections",
		payload,
		"",
		http.StatusCreated,
	)
	card := strings.TrimPrefix(rec.Header().Get(httplib.Location), "/api/v1")
	tag := rec.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, tag)

	return card, tag, rec
}

func TestPostgresHTTPCredentialReplacement(t *testing.T) {
	t.Parallel()

	_, editor, _ := newConnectionFixture(t)
	ctx := t.Context()
	requests := make(chan string, 10)
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests <- r.Header.Get(httplib.Authorization)

			w.WriteHeader(http.StatusNoContent)
		}),
	)

	defer server.Close()

	host := server.Listener.Addr().String()
	input := func(name, command string) string {
		return fmt.Sprintf(
			`{"name":%q,"kind":"http","properties":{"base_url":%q,"auth":"bearer"},"http_credential":%s}`,
			name,
			server.URL,
			command,
		)
	}
	first := input(
		"first",
		fmt.Sprintf(
			`{"action":"create","name":"Billing","host":%q,"value":"original-token"}`,
			host,
		),
	)
	card, tag, created := editor.createHTTPConnection(t, first)
	require.NotContains(t, created.Body.String(), "original-token")
	validateOpenAPIResponse(t, "POST /api/v1/connections", created)

	var item struct {
		ID         string `json:"id"`
		Credential struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Linked bool   `json:"linked"`
		} `json:"http_credential"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))
	require.True(t, item.Credential.Linked)
	require.Equal(t, "Billing", item.Credential.Name)
	require.NotEmpty(t, item.Credential.ID)
	require.Equal(t, "/connections/"+item.ID, card)

	secret := "/secrets/" + item.Credential.ID
	read := editor.call(t, http.MethodGet, secret, "", "", http.StatusOK)
	secretTag := read.Header().Get(httplib.HeaderETag)
	use := fmt.Sprintf(`{"action":"use","id":%q}`, item.Credential.ID)
	other, _, _ := editor.createHTTPConnection(t, input("second", use))

	probe := func(path, token string) {
		t.Helper()

		rec := editor.call(
			t,
			http.MethodPost,
			path+"/test",
			"",
			"",
			http.StatusOK,
		)
		require.Contains(t, rec.Body.String(), `"ok":true`)
		require.Len(t, requests, 1)
		require.Equal(t, "Bearer "+token, <-requests)
	}
	probe(other, "original-token")

	replace := fmt.Sprintf(
		`{"action":"replace","id":%q,"etag":%q,"host":%q,"value":"shared-token","confirm_all":true}`,
		item.Credential.ID,
		secretTag,
		host,
	)
	both := input("first", replace)
	editor.call(
		t,
		http.MethodPut,
		card,
		strings.Replace(both, "true", "false", 1),
		tag,
		http.StatusUnprocessableEntity,
	)

	// Сбой аудита подключения после записи секрета откатывает обе правки.
	_, err := editor.pool.Exec(
		ctx,
		`alter table audit_events add constraint fail_update check (action <> 'connection.update')`,
	)
	require.NoError(t, err)

	mutation := strings.Replace(
		both,
		`"auth"`,
		`"timeout":1000000000,"auth"`,
		1,
	)
	failed := editor.call(
		t,
		http.MethodPut,
		card,
		mutation,
		tag,
		http.StatusInternalServerError,
	)
	require.NotContains(t, failed.Body.String(), "shared-token")
	probe(other, "original-token")

	_, err = editor.pool.Exec(
		ctx,
		`alter table audit_events drop constraint fail_update`,
	)
	require.NoError(t, err)

	updated := editor.call(t, http.MethodPut, card, both, tag, http.StatusOK)
	require.NotContains(t, updated.Body.String(), "shared-token")
	require.Equal(t, tag, updated.Header().Get(httplib.HeaderETag))
	editor.call(t, http.MethodPut, card, mutation, tag, http.StatusConflict)
	probe(card, "shared-token")
	probe(other, "shared-token")

	local := input(
		"first",
		`{"action":"local"},"secrets":{"token":"local-token"}`,
	)
	detached := editor.call(t, http.MethodPut, card, local, tag, http.StatusOK)
	require.NotContains(t, detached.Body.String(), "local-token")
	require.NotContains(t, detached.Body.String(), item.Credential.ID)
	probe(card, "local-token")
	probe(other, "shared-token")

	var (
		stored       string
		replacements int
	)

	err = editor.pool.QueryRow(ctx, `
		select concat((select json_agg(c) from connections c),(select json_agg(s) from secrets s),json_agg(a)),
		       count(*) filter (where action='secret.update')
		from audit_events a`).Scan(&stored, &replacements)
	require.NoError(t, err)
	require.Equal(t, 1, replacements)

	for _, token := range []string{"original-token", "shared-token", "local-token"} {
		require.NotContains(t, stored, token)
	}
}

func TestPostgresHTTPUnchangedAfterCheck(t *testing.T) {
	t.Parallel()

	admin, editor, _ := newConnectionFixture(t)
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(
				httplib.Authorization,
			) != "Bearer no-change-token" ||
				r.Header.Get("X-Region") != "ru" {
				t.Error("unexpected check headers")
			}

			w.WriteHeader(http.StatusNoContent)
		}),
	)

	defer server.Close()

	body := func(headers, token string) string {
		raw := fmt.Sprintf(
			`{"name":"DemoHTTP","kind":"http","properties":{"base_url":%q,"headers":{%s}`,
			server.URL,
			headers,
		)
		if token == "null" {
			return raw + `},"secrets":{"token":null}}`
		}

		if token == "" {
			return raw + `,"auth":"bearer"}}`
		}

		return raw + fmt.Sprintf(
			`,"auth":"bearer"},"secrets":{"token":%q}}`,
			token,
		)
	}

	const (
		one = `"X-Region":"ru"`
		two = one + `,"X-Office":"spb"`
	)

	card, initial, _ := editor.createHTTPConnection(
		t,
		body(one, "no-change-token"),
	)

	probe := editor.call(
		t,
		http.MethodPost,
		card+"/test",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, probe.Body.String(), `"ok":true`)

	type state struct {
		record   string
		revision int
		changes  int
	}

	read := func() state {
		t.Helper()

		var current state

		err := admin.pool.QueryRow(t.Context(), `
			select row_to_json(c)::text, revision,
			(select count(*) from audit_events where action='connection.update')
			from connections c where name='DemoHTTP'`).Scan(&current.record, &current.revision, &current.changes)
		require.NoError(t, err)

		return current
	}
	previous := read()
	tag := initial

	for _, tc := range []struct {
		headers, token string
		change         bool
	}{
		{one, "", false},
		{one, "no-change-token", false},
		{two, "no-change-token", true},
		{`"X-Office":"spb",` + one, "", false},
		{two, "new-token", true},
		{two, "null", true},
		{two, "null", false},
	} {
		rec := admin.call(
			t,
			http.MethodPut,
			card,
			body(tc.headers, tc.token),
			tag,
			http.StatusOK,
		)
		next := rec.Header().Get(httplib.HeaderETag)
		current := read()

		if tc.change {
			require.NotEqual(t, tag, next)
			require.Equal(t, previous.revision+1, current.revision)
			require.Equal(t, previous.changes+1, current.changes)
		} else {
			require.Equal(t, tag, next)
			require.Equal(t, previous, current)
		}

		tag, previous = next, current
	}

	admin.call(
		t,
		http.MethodPut,
		card,
		body(two, "null"),
		initial,
		http.StatusConflict,
	)
	require.Equal(t, previous, read())
}

func TestPostgresHTTPCredentialAccess(t *testing.T) {
	t.Parallel()

	admin, editor, _ := newConnectionFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)

	defer cancel()

	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}),
	)

	defer server.Close()

	body := `{"name":"Private","host":"127.0.0.1","value":"restricted-token"}`
	secret := admin.call(
		t,
		http.MethodPost,
		"/secrets",
		body,
		"",
		http.StatusCreated,
	)
	path := secret.Header().Get(httplib.Location)
	id := strings.TrimPrefix(path, "/secrets/")
	secretTag := secret.Header().Get(httplib.HeaderETag)
	_, err := admin.pool.Exec(
		ctx,
		"update source_access set everyone_mask=2 where id=$1",
		id,
	)
	require.NoError(t, err)

	payload := fmt.Sprintf(
		`{"name":"linked","kind":"http","properties":{"base_url":%q,"auth":"bearer"},"http_credential":{"action":"use","id":%q}}`,
		server.URL,
		id,
	)
	card, tag, created := editor.createHTTPConnection(t, payload)
	require.Contains(t, created.Body.String(), id)
	require.NotContains(t, created.Body.String(), `"host"`)
	require.NotContains(t, created.Body.String(), "restricted-token")
	editor.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusOK)
	require.EqualValues(t, 1, calls.Load())

	replace := fmt.Sprintf(
		`"action":"replace","etag":%q,"host":"127.0.0.1","value":"new-token","confirm_all":true`,
		secretTag,
	)
	unallowed := strings.Replace(payload, `"action":"use"`, replace, 1)
	editor.call(t, http.MethodPut, card, unallowed, tag, http.StatusNotFound)

	// Отзыв завершается, пока повторное сохранение ждёт блокировку секрета.
	revoke, err := admin.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = revoke.Rollback(ctx) }()

	_, err = revoke.Exec(ctx, "select from secrets where id=$1 for update", id)
	require.NoError(t, err)

	_, err = revoke.Exec(
		ctx,
		"update source_access set everyone_mask=0 where id=$1",
		id,
	)
	require.NoError(t, err)

	done := make(chan *httptest.ResponseRecorder, 1)

	go func() { done <- editor.request(ctx, http.MethodPut, card, payload, tag) }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := admin.pool.QueryRow(ctx, `select exists(
			select from pg_stat_activity where $1=any(pg_blocking_pids(pid))
		)`, revoke.Conn().PgConn().PID()).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, revoke.Commit(ctx))

	rejected := <-done
	require.Equal(t, http.StatusNotFound, rejected.Code, rejected.Body.String())
	require.NotContains(t, rejected.Body.String(), "Private")

	view := editor.call(t, http.MethodGet, card, "", "", http.StatusOK)
	require.NotContains(t, view.Body.String(), id)
	require.NotContains(t, view.Body.String(), "Private")
	require.Contains(t, view.Body.String(), `"linked":true`)
	editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusForbidden)
	editor.call(
		t,
		http.MethodPost,
		"/connections/test",
		payload,
		"",
		http.StatusNotFound,
	)
	require.EqualValues(t, 1, calls.Load())
}

func TestPostgresHTTPCredentialDependencies(t *testing.T) {
	t.Parallel()

	admin, editor, _ := newConnectionFixture(t)
	secret := editor.call(
		t,
		http.MethodPost,
		"/secrets",
		`{"name":"Accounts","host":"example.test:8443","value":"accounts-token"}`,
		"",
		http.StatusCreated,
	)
	path := secret.Header().Get(httplib.Location)
	tag := secret.Header().Get(httplib.HeaderETag)
	link := fmt.Sprintf(
		`{"name":"private","kind":"http","properties":{"base_url":"https://example.test:8443","auth":"bearer"},"http_credential":{"action":"use","id":%q}}`,
		strings.TrimPrefix(path, "/secrets/"),
	)
	hidden, _, _ := admin.createHTTPConnection(t, link)
	connectionID := strings.TrimPrefix(hidden, "/connections/")
	move := `{"host":"example.test:9443","value":"replaced-token"}`
	conflict := editor.call(
		t,
		http.MethodPut,
		path,
		move,
		tag,
		http.StatusUnprocessableEntity,
	)
	blocked := editor.call(
		t,
		http.MethodDelete,
		path,
		"",
		tag,
		http.StatusConflict,
	)
	require.Contains(t, blocked.Body.String(), "resource_in_use")

	for _, resp := range []*httptest.ResponseRecorder{conflict, blocked} {
		require.NotContains(t, resp.Body.String(), "private")
		require.NotContains(t, resp.Body.String(), connectionID)
	}

	visible := admin.call(
		t,
		http.MethodDelete,
		path,
		"",
		tag,
		http.StatusConflict,
	)

	var inUse httplib.HTTPError

	require.NoError(t, json.Unmarshal(visible.Body.Bytes(), &inUse))
	require.Equal(t, []httplib.Dependency{
		{Type: "connection", ID: uuid.MustParse(connectionID)},
	}, inUse.Dependencies)

	admin.call(
		t,
		http.MethodPost,
		"/secrets",
		`{"name":"Override","host":"example.test:8443","value":"override-token"}`,
		"",
		http.StatusCreated,
	)

	source := `{"name":"public","kind":"http","properties":{"base_url":"https://example.test:8443"}}`
	card, sourceTag, _ := editor.createHTTPConnection(t, source)
	reportID := uuid.New()
	_, err := editor.pool.Exec(
		t.Context(),
		`insert into reports(id,name,archived,dsl)
	values($1,'hidden-report',true,'{"schema_version":2,"nodes":[
		{"id":"api","component":"src.http","connection":"public","properties":{"card_uuid":"/api","secret":"Accounts"}},
		{"id":"inherited","component":"src.http","connection":"private","properties":{"card_uuid":"/api"}},
		{"id":"explicit","component":"src.http","connection":"private","properties":{"card_uuid":"/api","secret":"Override"}}
	]}')`,
		reportID,
	)
	require.NoError(t, err)

	changed := strings.Replace(source, "8443", "9443", 1)
	rejected := editor.call(
		t,
		http.MethodPut,
		card,
		changed,
		sourceTag,
		http.StatusUnprocessableEntity,
	)
	require.NotContains(t, rejected.Body.String(), "hidden-report")
	require.NotContains(t, rejected.Body.String(), reportID.String())

	// Редактор видит отчёт, но не связь закрытого подключения с секретом.
	_, err = editor.pool.Exec(
		t.Context(),
		"update reports set everyone_mask=5 where id=$1",
		reportID,
	)
	require.NoError(t, err)

	nodes := func(f sharedEntityFixture) []string {
		t.Helper()

		read := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

		var detail dto.SecretResponse

		require.NoError(t, json.Unmarshal(read.Body.Bytes(), &detail))
		require.Len(t, detail.Usages, 1)
		require.Equal(t, reportID, detail.Usages[0].ID)

		return detail.Usages[0].NodeIDs
	}
	require.ElementsMatch(t, []string{"api", "inherited"}, nodes(admin))
	require.Equal(t, []string{"api"}, nodes(editor))
}

func TestPostgresHTTPCredentialProbe(t *testing.T) {
	t.Parallel()

	_, editor, _ := newConnectionFixture(t)
	second := httptest.NewServer(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("credentials sent to a different port")
		}),
	)

	defer second.Close()

	requests := make(chan http.Header, 10)
	first := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests <- r.Header.Clone()

			if r.URL.Path == "/redirect" {
				http.Redirect(w, r, second.URL, http.StatusFound)

				return
			}

			w.WriteHeader(http.StatusNoContent)
		}),
	)

	defer first.Close()

	const creds = "api:private-pass"

	host := first.Listener.Addr().String()
	input := func(name, url, props, cmd string) string {
		return fmt.Sprintf(
			`{"name":%q,"kind":"http","properties":{"base_url":%q,%s},"http_credential":%s}`,
			name,
			url,
			props,
			cmd,
		)
	}

	for _, tc := range []struct {
		name, props, auth, header string
	}{
		{"User", `"auth":"basic"`, "Basic " + base64.StdEncoding.EncodeToString([]byte(creds)), ""},
		{"Token", `"auth":"header","auth_header":"X-Test-Token"`, "", creds},
	} {
		cmd := fmt.Sprintf(
			`{"action":"create","name":%q,"host":%q,"value":%q}`,
			tc.name,
			host,
			creds,
		)
		payload := input(tc.name, first.URL, tc.props, cmd)
		probe := editor.call(
			t,
			http.MethodPost,
			"/connections/test",
			payload,
			"",
			http.StatusOK,
		)
		require.Contains(t, probe.Body.String(), `"ok":true`)
		require.NotContains(t, probe.Body.String(), "private-pass")

		card, tag, created := editor.createHTTPConnection(t, payload)
		editor.call(t, http.MethodPost, card+"/test", "", "", http.StatusOK)
		require.Len(t, requests, 2)

		for range 2 {
			headers := <-requests
			require.Equal(t, tc.auth, headers.Get(httplib.Authorization))
			require.Equal(t, tc.header, headers.Get(httplib.XTestToken))
		}

		var item struct {
			Link struct {
				ID string `json:"id"`
			} `json:"http_credential"`
		}

		require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))

		use := fmt.Sprintf(`{"action":"use","id":%q}`, item.Link.ID)
		wrong := input(tc.name, second.URL, tc.props, use)
		editor.call(
			t,
			http.MethodPost,
			"/connections/test",
			wrong,
			"",
			http.StatusUnprocessableEntity,
		)
		editor.call(
			t,
			http.MethodPut,
			card,
			wrong,
			tag,
			http.StatusUnprocessableEntity,
		)

		noChoice := fmt.Sprintf(
			`{"name":%q,"kind":"http","properties":{"base_url":%q,%s}}`,
			tc.name,
			"https://"+host,
			tc.props,
		)
		editor.call(
			t,
			http.MethodPut,
			card,
			noChoice,
			tag,
			http.StatusUnprocessableEntity,
		)

		redirect := input(tc.name, first.URL+"/redirect", tc.props, use)
		rejected := editor.call(
			t,
			http.MethodPost,
			"/connections/test",
			redirect,
			"",
			http.StatusOK,
		)
		require.Contains(t, rejected.Body.String(), "redirect_rejected")
		require.NotContains(t, rejected.Body.String(), "private-pass")
		require.Len(t, requests, 1)
		<-requests
	}
}

func TestPostgresCredentialMoveAndBasicDependency(t *testing.T) {
	t.Parallel()

	_, editor, _ := newConnectionFixture(t)

	const initial = `{"name":"mobile","kind":"http","properties":{"base_url":"https://a.test","auth":"bearer"},"http_credential":{"action":"create","name":"mobile-auth","host":"a.test","value":"original"}}`

	card, tag, created := editor.createHTTPConnection(t, initial)

	var item struct {
		Credential struct {
			ID string `json:"id"`
		} `json:"http_credential"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))

	id := item.Credential.ID
	path := "/secrets/" + id
	duplicate := editor.call(
		t,
		http.MethodPost,
		"/connections",
		strings.Replace(initial, `"mobile"`, `"other"`, 1),
		"",
		http.StatusConflict,
	)
	require.Contains(t, duplicate.Body.String(), "secret_name_conflict")

	secretTag := func() string {
		return editor.call(t, http.MethodGet, path, "", "", http.StatusOK).
			Header().
			Get(httplib.HeaderETag)
	}
	replace := func(etag, value string) string {
		return fmt.Sprintf(
			`{"name":"mobile","kind":"http","properties":{"base_url":"https://b.test","auth":"bearer"},"http_credential":{"action":"replace","id":%q,"etag":%q,"host":"b.test","value":%q,"confirm_all":true}}`,
			id,
			etag,
			value,
		)
	}
	old := secretTag()
	moved := editor.call(
		t,
		http.MethodPut,
		card,
		replace(old, "user:pass"),
		tag,
		http.StatusOK,
	)

	tag = moved.Header().Get(httplib.HeaderETag)

	current := secretTag()
	require.NotEqual(t, old, current)

	stale := editor.call(
		t,
		http.MethodPut,
		card,
		replace(old, "invalid"),
		tag,
		http.StatusConflict,
	)

	var conflict httplib.HTTPError

	require.NoError(t, json.Unmarshal(stale.Body.Bytes(), &conflict))
	require.Equal(t, current, conflict.ETag)
	require.EqualValues(t, 2, conflict.Revision)

	// Узел архивного отчёта переопределяет Bearer подключения.
	_, err := editor.pool.Exec(
		t.Context(),
		`insert into reports(id,name,archived,dsl)
    values($1,'archived-basic',true,'{"schema_version":2,"nodes":[
      {"id":"api","component":"src.http","connection":"mobile","properties":{"card_uuid":"/api","options":{"auth":"basic"}}}
    ]}')`,
		uuid.New(),
	)
	require.NoError(t, err)
	editor.call(
		t,
		http.MethodPut,
		card,
		replace(current, "invalid"),
		tag,
		http.StatusUnprocessableEntity,
	)
	require.Equal(t, current, secretTag())

	_, err = editor.pool.Exec(
		t.Context(),
		`delete from reports where name='archived-basic'`,
	)
	require.NoError(t, err)

	editor.createHTTPConnection(
		t,
		fmt.Sprintf(
			`{"name":"other","kind":"http","properties":{"base_url":"https://b.test","auth":"basic"},"http_credential":{"action":"use","id":%q}}`,
			id,
		),
	)
	editor.call(
		t,
		http.MethodPut,
		card,
		replace(current, "invalid"),
		tag,
		http.StatusUnprocessableEntity,
	)
	editor.call(
		t,
		http.MethodPut,
		path,
		`{"host":"b.test","value":"invalid"}`,
		current,
		http.StatusUnprocessableEntity,
	)
	require.Equal(t, current, secretTag())
}
