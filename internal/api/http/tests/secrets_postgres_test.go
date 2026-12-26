package tests

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresSecrets(t *testing.T) {
	t.Parallel()

	const (
		endpoint = "/secrets"
		initial  = "secret-integration-initial"
		replaced = "secret-integration-replacement"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)

	secretStore := store.NewSecretStore(pool, key)
	r := httplib.NewRouter()
	http2.RegisterSecretRoutes(
		common.NewPermRouter(r),
		handlers.NewSecretsHandler(
			secretStore, service.NewSecretWriter(pool, key), 1<<20, log,
		),
	)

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

	editor.actor.Method = audit.MethodSession

	for _, host := range []string{" ", "https://example.test", "example.test/api"} {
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
	require.True(
		t,
		strings.HasSuffix(created.Header().Get(httplib.Location), target),
	)

	etag := created.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, etag)

	archivedID := uuid.New()

	_, err = pool.Exec(ctx, `
		insert into reports (id, name, dsl, archived)
		values ($1, 'archived-billing',
		 '{"nodes":[{"id":"billing-http","component":"src.http","properties":{"card_uuid":"https://example.test:8443/data","secret":"Billing"}}]}', true)
	`, archivedID)
	require.NoError(t, err)

	access := target + "/access"
	hiddenSecret := editor.call(
		t,
		http.MethodGet,
		target,
		"",
		"",
		http.StatusNotFound,
	)
	require.Empty(t, hiddenSecret.Header().Get(httplib.HeaderETag))
	editor.call(t, http.MethodGet, access, "", "", http.StatusNotFound)

	readAccess := admin.call(t, http.MethodGet, access, "", "", http.StatusOK)
	accessTag := readAccess.Header().Get(httplib.HeaderETag)
	assignment := `{"owner_id":"` + adminID.String() + `","owner":{"view":true,"edit":true,"use":true},"groups":{"view":false,"edit":false,"use":false},"everyone":{"view":true,"edit":true,"use":false},"group_ids":[]}`
	admin.call(
		t,
		http.MethodPut,
		access,
		assignment,
		accessTag,
		http.StatusNoContent,
	)
	admin.call(
		t,
		http.MethodPut,
		access,
		assignment,
		accessTag,
		http.StatusConflict,
	)

	mine := editor.call(
		t,
		http.MethodGet,
		endpoint+"?mine=true",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[],"total":0}`, mine.Body.String())
	editor.call(t, http.MethodGet, access, "", "", http.StatusForbidden)

	hidden := editor.call(t, http.MethodGet, target, "", "", http.StatusOK)
	require.NotContains(t, hidden.Body.String(), "billing-http")
	require.NotContains(t, hidden.Body.String(), archivedID.String())

	rejectedHost := editor.call(
		t,
		http.MethodPut,
		target,
		`{"host":"other.example.test","value":"new"}`,
		etag,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, rejectedHost.Body.String(), `"path":"/host"`)
	require.Contains(t, rejectedHost.Body.String(), "secret_host_conflict")
	require.NotContains(t, rejectedHost.Body.String(), "billing-http")
	require.NotContains(t, rejectedHost.Body.String(), archivedID.String())

	_, err = pool.Exec(
		ctx,
		"update reports set everyone_mask=5 where id=$1",
		archivedID,
	)
	require.NoError(t, err)

	got := editor.call(t, http.MethodGet, target, "", "", http.StatusOK)
	require.Equal(t, etag, got.Header().Get(httplib.HeaderETag))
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

	newTag := updated.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, newTag)
	require.NotEqual(t, etag, newTag)
	admin.call(t, http.MethodPut, target, rightPort, etag, http.StatusConflict)

	value, host, err = secretStore.Get(ctx, "Billing")
	require.NoError(t, err)
	require.Equal(t, replaced, value)
	require.Equal(t, "***", secret.Redact(replaced))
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

	runID := uuid.New()

	_, err = pool.Exec(ctx, `
		insert into runs (id, kind, state, report_id, snapshot)
		values ($1, 'web', 'queued', $2, jsonb_build_object('secrets',
			jsonb_build_object('Billing', jsonb_build_object('id', $3::uuid, 'revision', 2))))
	`, runID, archivedID, secretID)
	require.NoError(t, err)

	read := admin.call(t, http.MethodGet, target, "", "", http.StatusOK)
	require.Contains(t, read.Body.String(), `"usages":[]`)
	require.Contains(t, read.Body.String(), `"run_ids":["`+runID.String()+`"]`)

	// A pending run blocks deletion, but only current DSL constrains the host.
	updated = admin.call(
		t,
		http.MethodPut,
		target,
		`{"host":"another.example.test","value":"`+replaced+`"}`,
		newTag,
		http.StatusOK,
	)
	newTag = updated.Header().Get(httplib.HeaderETag)
	require.Contains(
		t,
		updated.Body.String(),
		`"run_ids":["`+runID.String()+`"]`,
	)

	for _, state := range []string{"queued", "running"} {
		_, err = pool.Exec(
			ctx,
			"update runs set state = $1 where id = $2",
			state,
			runID,
		)
		require.NoError(t, err)

		blocked := admin.call(
			t,
			http.MethodDelete,
			target,
			"",
			newTag,
			http.StatusConflict,
		)
		require.Contains(t, blocked.Body.String(), "resource_in_use")
		require.Contains(
			t,
			blocked.Body.String(),
			`"dependencies":[{"type":"run","id":"`+runID.String()+`"}]`,
		)
	}

	_, err = pool.Exec(
		ctx,
		"update runs set state = 'succeeded' where id = $1",
		runID,
	)
	require.NoError(t, err)
	admin.call(t, http.MethodDelete, target, "", newTag, http.StatusNoContent)
	admin.call(t, http.MethodGet, target, "", "", http.StatusNotFound)

	var (
		changes int
		details string
	)

	err = pool.QueryRow(ctx, `
		select count(*) filter (where object_type = 'secret' and object_key = $1 and result = 'success'),
		       coalesce(string_agg(details::text, ' '), '')
		from audit_events
	`, id).Scan(&changes, &details)
	require.NoError(t, err)
	require.Equal(t, 5, changes)
	editor.call(t, http.MethodPost, endpoint, request, "", http.StatusConflict)

	own := editor.call(
		t,
		http.MethodPost,
		endpoint,
		strings.Replace(request, "Billing", "Private", 1),
		"",
		http.StatusCreated,
	)
	require.Contains(t, own.Body.String(), `"manage":true`)

	checkSecretTransfer(t, editor, admin, own.Header().Get(httplib.Location))

	for _, sensitive := range []string{initial, replaced, encrypted, `"value"`, `"hash"`} {
		require.NotContains(t, details, sensitive)
	}
}

func checkSecretTransfer(
	t *testing.T,
	owner, admin sharedEntityFixture,
	path string,
) {
	t.Helper()

	ctx := t.Context()
	member, group := uuid.New(), uuid.New()
	_, err := owner.pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'other','Other','local','editor','unused')`,
		member,
	)
	require.NoError(t, err)

	_, err = owner.pool.Exec(
		ctx,
		"insert into access_groups(id,name,name_norm) values ($1,'Test','test')",
		group,
	)
	require.NoError(t, err)

	_, err = owner.pool.Exec(
		ctx,
		"insert into account_groups values ($1,$2)",
		member,
		group,
	)
	require.NoError(t, err)

	other := owner

	other.actor = auth.Principal{
		AccountID: member,
		Login:     "other",
		Role:      auth.RoleEditor,
		Method:    audit.MethodToken,
	}

	access := path + "/access"
	set := func(id uuid.UUID, groups string) {
		t.Helper()

		read := owner.call(t, http.MethodGet, access, "", "", http.StatusOK)
		body := `{"owner_id":"` + id.String() + `","owner":{"view":true,"edit":true,"use":true},
 "groups":{"view":false,"edit":false,"use":true},"everyone":{"view":false,"edit":false,"use":false},
 "group_ids":[` + groups + `]}`
		owner.call(
			t,
			http.MethodPut,
			access,
			body,
			read.Header().Get(httplib.HeaderETag),
			http.StatusNoContent,
		)
	}
	mask := func(want int) {
		t.Helper()

		var got int

		require.NoError(
			t,
			owner.pool.QueryRow(ctx, `select source_permissions(id,$1) from secrets where name='Private'`, member).
				Scan(&got),
		)
		require.Equal(t, want, got)
	}
	mask(0)
	set(owner.actor.AccountID, `"`+group.String()+`"`)
	mask(2)
	other.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
	set(owner.actor.AccountID, "")
	mask(0)
	set(member, "")
	mask(7)
	owner.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
	other.call(t, http.MethodGet, access, "", "", http.StatusOK)
	admin.call(t, http.MethodGet, access, "", "", http.StatusOK)
}
