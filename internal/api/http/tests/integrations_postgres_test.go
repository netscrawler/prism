package tests

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/api/http/dto"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/integration"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresIntegrations(t *testing.T) {
	t.Parallel()

	const (
		path     = "/api/v1/integrations/smb"
		disable  = `{"enabled":false}`
		password = "private-smb-value"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	_, err = integration.New(pool, key).Startup(ctx, smtp.Config{}, smb.Config{
		Active:   true,
		User:     "user",
		Address:  "server:445",
		Share:    "files",
		Password: password,
	}, func(smb.Config) error { return nil }, &integration.Bots{})
	require.NoError(t, err)

	call := newAuthCall(t, pool)
	id := uuid.New()
	hash, err := auth.HashPassword("test-admin-password")
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into accounts(id,login,source,role,password_hash)
		values ($1,'admin','local','admin',$2)`,
		id,
		hash,
	)
	require.NoError(t, err)

	rec := call(
		authClient{},
		http.MethodPost,
		"login",
		`{"login":"admin","password":"test-admin-password"}`,
		http.StatusOK,
	)

	var me dto.MeResponse

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))

	session := authClient{
		cookie: rec.Result().Cookies()[0],
		csrf:   *me.CSRFToken,
	}
	actor := audit.WithActor(
		ctx,
		audit.Actor{ID: id, Login: "admin", Method: audit.MethodSession},
	)
	tok, err := auth.NewSessions(pool).CreateToken(actor, id, "test", 1)
	require.NoError(t, err)

	token := authClient{bearer: tok.Token}

	status := call(
		token,
		http.MethodGet,
		"/api/v1/system/status",
		"",
		http.StatusOK,
	)
	require.NotContains(t, status.Body.String(), password)
	require.NotContains(t, status.Body.String(), "server:445")

	get := call(token, http.MethodGet, path, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET /api/v1/integrations/{channel}", get)
	require.NotContains(t, get.Body.String(), password)
	require.Contains(t, get.Body.String(), `"has_password":true`)
	require.Equal(t, "no-store", get.Header().Get(httplib.CacheControl))
	call(
		token,
		http.MethodGet,
		"/api/v1/integrations/other",
		"",
		http.StatusNotFound,
	)
	call(token, http.MethodPut, path, disable, http.StatusPreconditionRequired)

	token.etag = get.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, token.etag)

	session.etag = token.etag

	noCSRF := session

	noCSRF.csrf = ""
	call(noCSRF, http.MethodPut, path, disable, http.StatusForbidden)
	call(noCSRF, http.MethodPost, path+"/check", disable, http.StatusForbidden)
	call(session, http.MethodPost, path+"/check", disable, http.StatusNoContent)
	call(
		token,
		http.MethodPut,
		"/api/v1/integrations/smtp",
		disable,
		http.StatusBadRequest,
	)

	malformed := call(
		token,
		http.MethodPut,
		path,
		`{"private-smb-value":1}`,
		http.StatusBadRequest,
	)
	require.NotContains(t, malformed.Body.String(), password)

	const changed = `{"enabled":true,"user":"user","address":"new:445","share":"files"`

	for _, value := range []string{"null", `""`} {
		bad := call(
			token,
			http.MethodPut,
			path,
			changed+`,"password":`+value+"}",
			http.StatusUnprocessableEntity,
		)
		require.Contains(t, bad.Body.String(), "validation_failed")
	}

	check := call(
		token,
		http.MethodPost,
		path+"/check",
		changed+"}",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, check.Body.String(), "password_required")
	validateOpenAPIResponse(
		t,
		"POST /api/v1/integrations/{channel}/check",
		check,
	)

	missingKey := call(
		token,
		http.MethodPut,
		path,
		changed+`,"password":"private-smb-value"}`,
		http.StatusServiceUnavailable,
	)
	require.NotContains(t, missingKey.Body.String(), password)
	require.Contains(t, missingKey.Body.String(), "secrets_key_unavailable")

	saved := call(token, http.MethodPut, path, disable, http.StatusOK)
	validateOpenAPIResponse(t, "PUT /api/v1/integrations/{channel}", saved)
	require.NotContains(t, saved.Body.String(), password)

	latest := saved.Header().Get(httplib.HeaderETag)
	require.NotEqual(t, token.etag, latest)

	for _, method := range []string{http.MethodPut, http.MethodPost} {
		url := path
		if method == http.MethodPost {
			url += "/check"
		}

		conflict := call(session, method, url, disable, http.StatusConflict)
		require.Equal(t, latest, conflict.Header().Get(httplib.HeaderETag))
		require.Contains(t, conflict.Body.String(), "version_conflict")
	}

	var events string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select string_agg(row_to_json(a)::text,'') from audit_events a where object_type='integration'`).
			Scan(&events),
	)
	require.Contains(t, events, "integration.update")
	require.Contains(t, events, "integration.check")
	require.NotContains(t, events, password)
}

func TestPostgresBotIntegrations(t *testing.T) {
	t.Parallel()

	const (
		path  = "/api/v1/integrations/telegram"
		token = "1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	settings := integration.New(pool, key)

	_, err = settings.Startup(
		ctx,
		smtp.Config{},
		smb.Config{},
		nil,
		&integration.Bots{},
	)
	require.NoError(t, err)

	call := newAuthCallWithIntegrations(t, pool, settings)
	client := func(login, role, perms string) authClient {
		t.Helper()

		id := uuid.New()
		_, err := pool.Exec(
			ctx,
			`insert into accounts(id,login,source,role,permissions,password_hash)
			values ($1,$2,'local',$3,$4::text[],'unused')`,
			id,
			login,
			role,
			perms,
		)
		require.NoError(t, err)

		actor := audit.WithActor(
			ctx,
			audit.Actor{ID: id, Login: login, Method: audit.MethodSession},
		)
		tok, err := auth.NewSessions(pool).CreateToken(actor, id, "test", 1)
		require.NoError(t, err)

		return authClient{bearer: tok.Token}
	}

	first := client("first", "admin", "{}")
	second := client("second", "admin", "{}")
	editor := client("editor", "editor", "{manage_delivery}")

	for _, url := range []string{path, "/api/v1/integrations/max"} {
		for _, admin := range []*authClient{&first, &second} {
			get := call(*admin, http.MethodGet, url, "", http.StatusOK)

			admin.etag = get.Header().Get(httplib.HeaderETag)
			call(
				*admin,
				http.MethodPost,
				url+"/check",
				`{"enabled":false}`,
				http.StatusNoContent,
			)
		}

		editor.etag = first.etag
		call(editor, http.MethodGet, url, "", http.StatusForbidden)
		call(
			editor,
			http.MethodPost,
			url+"/check",
			`{"enabled":false}`,
			http.StatusForbidden,
		)
		call(
			editor,
			http.MethodPut,
			url,
			`{"enabled":false}`,
			http.StatusForbidden,
		)
	}

	api := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write(
				[]byte(
					`{"ok":true,"result":{"id":1234567890,"is_bot":true,"username":"prism_bot","first_name":"Prism"}}`,
				),
			)
		}),
	)
	defer api.Close()

	first.etag = call(
		first,
		http.MethodGet,
		path,
		"",
		http.StatusOK,
	).Header().
		Get(httplib.HeaderETag)
	second.etag = first.etag

	input := `{"enabled":true,"api_proxy":"` + api.URL + `","token":`

	for _, invalid := range []string{"null", `""`, "123"} {
		call(
			first,
			http.MethodPost,
			path+"/check",
			input+invalid+"}",
			http.StatusUnprocessableEntity,
		)
	}

	input += `"` + token + `"`

	check := call(
		first,
		http.MethodPost,
		path+"/check",
		input+"}",
		http.StatusOK,
	)
	validateOpenAPIResponse(
		t,
		"POST /api/v1/integrations/{channel}/check",
		check,
	)
	require.Contains(t, check.Body.String(), `"bot_id":"1234567890"`)
	require.Contains(t, check.Body.String(), `"bot_username":"prism_bot"`)
	require.NotContains(t, check.Body.String(), token)

	call(
		second,
		http.MethodPut,
		path,
		input+"}",
		http.StatusUnprocessableEntity,
	)

	saved := call(
		second,
		http.MethodPut,
		path,
		input+`,"bot_id":"1234567890"}`,
		http.StatusOK,
	)
	validateOpenAPIResponse(t, "PUT /api/v1/integrations/{channel}", saved)
	require.NotContains(t, saved.Body.String(), token)
	require.Contains(t, saved.Body.String(), `"has_token":true`)
	call(first, http.MethodPut, path, `{"enabled":false}`, http.StatusConflict)

	var events string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select string_agg(row_to_json(a)::text,'') from audit_events a where object_type='integration'`).
			Scan(&events),
	)
	require.NotContains(t, events, token)
}
