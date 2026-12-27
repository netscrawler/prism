package tests

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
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
	}, func(smb.Config) error { return nil })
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
