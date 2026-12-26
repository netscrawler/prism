package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPublicLinkManagement(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	ctx := t.Context()
	report, required, inactive, archived := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err := f.pool.Exec(ctx, `
		insert into reports (id, name, dsl, active, archived) values
		($1, 'ready', '{"schema_version":2,"nodes":[{"id":"out","component":"snk.report","properties":{"formats":["pdf","csv"]}},
           {"id":"other","component":"snk.report","properties":{"formats":["pdf"]}}]}', true, false),
		($2, 'required', '{"schema_version":2,"parameters":[{"name":"region","type":"string","required":true}]}', true, false),
		($3, 'inactive', '{"schema_version":2}', false, false),
		($4, 'archived', '{"schema_version":2}', false, true)
	`, report, required, inactive, archived)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		ctx,
		"update reports set owner_id=$1",
		f.actor.AccountID,
	)
	require.NoError(t, err)

	const createBody = `{"confirm":true,"expires_at":null}`

	links := "/reports/" + report.String() + "/links"
	f.call(t, http.MethodPost, links, createBody, "", http.StatusForbidden)

	publisher := f

	publisher.actor.Permissions = []string{string(auth.PermPublishReports)}
	publisher.call(
		t,
		http.MethodPost,
		links,
		createBody,
		"",
		http.StatusForbidden,
	)

	_, err = f.pool.Exec(
		ctx,
		`update accounts set permissions = array['publish_reports'] where id = $1`,
		f.actor.AccountID,
	)
	require.NoError(t, err)

	for _, body := range []string{`{"confirm":true}`, `{"confirm":false,"expires_at":null}`} {
		publisher.call(
			t,
			http.MethodPost,
			links,
			body,
			"",
			http.StatusBadRequest,
		)
	}

	past := publisher.call(
		t,
		http.MethodPost,
		links,
		`{"confirm":true,"expires_at":"2000-01-01T00:00:00Z"}`,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, past.Body.String(), `"error":"invalid_expiry"`)

	missing := publisher.call(
		t,
		http.MethodPost,
		"/reports/"+required.String()+"/links",
		createBody,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, missing.Body.String(), `"error":"param_missing"`)

	publisher.call(
		t,
		http.MethodPost,
		"/reports/"+uuid.NewString()+"/links",
		createBody,
		"",
		http.StatusNotFound,
	)

	for _, id := range []uuid.UUID{inactive, archived} {
		rejected := publisher.call(
			t, http.MethodPost, "/reports/"+id.String()+"/links",
			createBody, "", http.StatusUnprocessableEntity,
		)
		require.Contains(t, rejected.Body.String(), `"error":"report_inactive"`)
	}

	expires := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	created := publisher.call(
		t,
		http.MethodPost,
		links,
		`{"confirm":true,"expires_at":"`+expires.Format(time.RFC3339)+`"}`,
		"",
		http.StatusCreated,
	)

	var result struct {
		ID  uuid.UUID `json:"id"`
		URL string    `json:"url"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &result))
	require.NotEqual(t, uuid.Nil, result.ID)
	require.Contains(t, created.Body.String(), result.URL+"?download=pdf")
	require.Contains(t, created.Body.String(), result.URL+"?download=csv")

	encoded, found := strings.CutPrefix(result.URL, "/api/v1/public/report/")
	require.True(t, found)

	token, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	require.NoError(t, err)
	require.Len(t, token, 32)

	digest := sha256.Sum256(token)

	var (
		storedHash    []byte
		storedOutputs []byte
		authorID      uuid.UUID
		storedExpiry  time.Time
	)

	require.NoError(
		t,
		f.pool.QueryRow(ctx, `select token_hash, author_id, expires_at, outputs from public_links where id = $1`, result.ID).
			Scan(&storedHash, &authorID, &storedExpiry, &storedOutputs),
	)
	require.Equal(t, digest[:], storedHash)
	require.JSONEq(
		t,
		`[{"node_id":"out","format":"pdf"},{"node_id":"out","format":"csv"}]`,
		string(storedOutputs),
	)
	require.Equal(t, f.actor.AccountID, authorID)
	require.True(t, expires.Equal(storedExpiry))

	listed := f.call(t, http.MethodGet, links, "", "", http.StatusOK)
	require.Contains(t, listed.Body.String(), result.ID.String())
	require.Contains(t, listed.Body.String(), `"author_login":"editor"`)
	require.Contains(t, listed.Body.String(), `"status":"active"`)
	require.NotContains(t, listed.Body.String(), encoded)
	require.NotContains(t, listed.Body.String(), `"token_hash"`)
	require.NotContains(t, listed.Body.String(), `"url"`)

	other := f.call(
		t,
		http.MethodGet,
		"/reports/"+required.String()+"/links",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[]}`, other.Body.String())

	path := "/links/" + result.ID.String()
	f.call(t, http.MethodDelete, path, "", "", http.StatusNoContent)

	var (
		revokedAt, repeatedAt time.Time
		reason                string
	)

	require.NoError(t, f.pool.QueryRow(
		ctx,
		`select revoked_at, revoke_reason from public_links where id = $1`,
		result.ID,
	).Scan(&revokedAt, &reason))
	require.Equal(t, "manual", reason)

	f.call(t, http.MethodDelete, path, "", "", http.StatusNoContent)
	require.NoError(
		t,
		f.pool.QueryRow(ctx, `select revoked_at from public_links where id = $1`, result.ID).
			Scan(&repeatedAt),
	)
	require.Equal(t, revokedAt, repeatedAt)

	listed = f.call(t, http.MethodGet, links, "", "", http.StatusOK)
	require.Contains(t, listed.Body.String(), `"status":"revoked"`)
	publisher.call(
		t,
		http.MethodPost,
		links,
		createBody,
		"",
		http.StatusCreated,
	)
	f.call(
		t,
		http.MethodDelete,
		"/links/"+uuid.NewString(),
		"",
		"",
		http.StatusNotFound,
	)

	var events []string

	require.NoError(t, f.pool.QueryRow(ctx, `
		select array_agg(action order by action) from audit_events where object_key = $1
	`, result.ID.String()).Scan(&events))
	require.Equal(
		t,
		[]string{"public_link.create", "public_link.revoke"},
		events,
	)
}
