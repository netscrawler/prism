package http

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/service"
	"support_bot/internal/store"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresLKSecrets(t *testing.T) {
	t.Parallel()

	const (
		endpoint = "/secrets"
		initial  = "secret-integration-initial"
		replaced = "secret-integration-replacement"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(ctx, nil, sqlcgen.New(pool), key, log)
	require.NoError(t, err)

	secretStore := store.NewSecretStore(pool, key)
	r := httplib.NewRouter()
	registerSecretRoutes(authmw.NewPermRouter(r), handlers.NewSecretsHandler(
		secretStore, service.NewSecretWriter(pool, key, source), 1<<20, log,
	))

	adminID, editorID := uuid.New(), uuid.New()

	_, err = pool.Exec(ctx, `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'secretadmin', 'Admin', 'local', 'admin', 'unused'),
		       ($2, 'secreteditor', 'Editor', 'local', 'editor', 'unused')
	`, adminID, editorID)
	require.NoError(t, err)

	admin := sharedEntityFixture{
		pool: pool,
		mux:  r.Mux(),
		actor: auth.Principal{
			AccountID: adminID,
			Login:     "secretadmin",
			Role:      auth.RoleAdmin,
			Method:    audit.MethodToken,
		},
	}
	editor := sharedEntityFixture{
		pool: pool,
		mux:  r.Mux(),
		actor: auth.Principal{
			AccountID: editorID,
			Login:     "secreteditor",
			Role:      auth.RoleEditor,
			Method:    audit.MethodToken,
		},
	}

	request := `{"name":"Billing","host":" EXAMPLE.TEST ","value":"` + initial + `"}`
	editor.call(t, http.MethodPost, endpoint, request, "", http.StatusForbidden)

	for _, host := range []string{"https://example.test", "example.test/api"} {
		bad := `{"name":"Billing","host":"` + host + `","value":"` + initial + `"}`
		response := admin.call(
			t,
			http.MethodPost,
			endpoint,
			bad,
			"",
			http.StatusUnprocessableEntity,
		)
		require.NotContains(t, response.Body.String(), initial)
	}

	created := admin.call(
		t,
		http.MethodPost,
		endpoint,
		request,
		"",
		http.StatusCreated,
	)

	var metadata map[string]any

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &metadata))

	id, ok := metadata["id"].(string)
	require.True(t, ok)

	secretID, err := uuid.Parse(id)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, secretID)
	require.Equal(t, "example.test", metadata["host"])
	require.Equal(
		t,
		map[string]any{"id": adminID.String(), "login": "secretadmin"},
		metadata["updated_by"],
	)
	require.NotContains(t, metadata, "value")
	require.NotContains(t, metadata, "hash")
	require.NotContains(t, created.Body.String(), initial)

	target := endpoint + "/" + id
	require.True(t, strings.HasSuffix(created.Header().Get("Location"), target))

	etag := created.Header().Get("ETag")
	require.NotEmpty(t, etag)

	archivedID := uuid.New()

	_, err = pool.Exec(ctx, `
		insert into reports (id, name, dsl, archived)
		values ($1, 'archived-billing',
		 '{"nodes":[{"id":"billing-http","component":"src.http","properties":{"card_uuid":"https://example.test:8443/data","secret":"Billing"}}]}', true)
	`, archivedID)
	require.NoError(t, err)

	got := editor.call(t, http.MethodGet, target, "", "", http.StatusOK)
	require.Equal(t, etag, got.Header().Get("ETag"))
	require.Contains(t, got.Body.String(), "billing-http")
	require.NotContains(t, got.Body.String(), initial)

	page := editor.call(
		t,
		http.MethodGet,
		endpoint+"?q=billing&limit=1",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(t, page.Body.String(), "billing-http")
	require.NotContains(t, page.Body.String(), initial)

	editor.call(t, http.MethodDelete, target, "", etag, http.StatusForbidden)
	admin.call(
		t,
		http.MethodDelete,
		target,
		"",
		"",
		http.StatusPreconditionRequired,
	)

	inUse := admin.call(
		t,
		http.MethodDelete,
		target,
		"",
		etag,
		http.StatusConflict,
	)
	require.Contains(t, inUse.Body.String(), "resource_in_use")
	require.Contains(t, inUse.Body.String(), archivedID.String())

	wrongPort := `{"host":"example.test:443","value":"` + replaced + `"}`
	rejected := admin.call(
		t,
		http.MethodPut,
		target,
		wrongPort,
		etag,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, rejected.Body.String(), "billing-http")
	require.NotContains(t, rejected.Body.String(), replaced)

	value, host, err := secretStore.Get(ctx, "Billing")
	require.NoError(t, err)
	require.Equal(t, initial, value)
	require.Equal(t, "example.test", host)

	rightPort := `{"host":"example.test:8443","value":"` + replaced + `"}`
	updated := admin.call(
		t,
		http.MethodPut,
		target,
		rightPort,
		etag,
		http.StatusOK,
	)
	require.NotContains(t, updated.Body.String(), replaced)

	newTag := updated.Header().Get("ETag")
	require.NotEmpty(t, newTag)
	require.NotEqual(t, etag, newTag)
	admin.call(t, http.MethodPut, target, rightPort, etag, http.StatusConflict)

	value, host, err = secretStore.Get(ctx, "Billing")
	require.NoError(t, err)
	require.Equal(t, replaced, value)
	require.Equal(t, "example.test:8443", host)

	var encrypted string

	require.NoError(
		t,
		pool.QueryRow(ctx, "select value from secrets where id = $1", secretID).
			Scan(&encrypted),
	)
	require.NotEqual(t, replaced, encrypted)
	require.NotContains(t, updated.Body.String(), encrypted)

	_, err = pool.Exec(ctx, "delete from reports where id = $1", archivedID)
	require.NoError(t, err)
	admin.call(t, http.MethodDelete, target, "", newTag, http.StatusNoContent)
	admin.call(t, http.MethodGet, target, "", "", http.StatusNotFound)

	var (
		changes int
		details string
	)

	err = pool.QueryRow(ctx, `
		select count(*), coalesce(string_agg(details::text, ' '), '')
		from audit_events where object_type = 'secret' and object_key = $1 and result = 'success'
	`, id).Scan(&changes, &details)
	require.NoError(t, err)
	require.Equal(t, 3, changes)

	for _, sensitive := range []string{initial, replaced, encrypted, `"value"`, `"hash"`} {
		require.NotContains(t, details, sensitive)
	}
}
