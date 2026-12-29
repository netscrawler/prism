package tests

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"prism/internal/auth"
	"prism/internal/exploration"
	"prism/internal/export/table"
	"prism/internal/processor/duck"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationFiles(t *testing.T) {
	t.Parallel()

	const (
		path    = "/api/v1/exploration-sessions"
		history = "/api/v1/exploration-history"
		body    = "team\nprivate\n"
	)

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleEditor)
	_, other := fixture.account(t, auth.RoleAdmin)
	user := authClient{bearer: token}
	upload := authClient{bearer: token, contentType: "application/octet-stream"}
	call := newAuthCall(t, pool)
	create := func() string {
		t.Helper()

		var session struct {
			ID uuid.UUID `json:"id"`
		}

		rec := call(user, http.MethodPost, path, "", http.StatusCreated)
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &session))

		return path + "/" + session.ID.String()
	}
	session := create()

	parquet := filepath.Join(t.TempDir(), "invalid.parquet")
	require.NoError(t, duck.WriteParquet(t.Context(), parquet, &table.Table{
		Columns: []table.Column{{Name: "value", Type: table.Number}},
		Rows:    [][]any{{math.NaN()}},
	}))

	raw, err := os.ReadFile(parquet)
	require.NoError(t, err)
	call(
		upload,
		http.MethodPost,
		session+"/files?format=parquet",
		string(raw),
		http.StatusBadRequest,
	)

	_, err = pool.Exec(
		t.Context(),
		`update exploration_limits set limits=limits || '{"file_bytes":13}'`,
	)
	require.NoError(t, err)

	files := session + "/files?format=csv"
	call(user, http.MethodPost, files, body, http.StatusUnsupportedMediaType)

	for _, suffix := range []string{"&format=json", "&path=x", "&exploration_id=", "x"} {
		call(upload, http.MethodPost, files+suffix, body, http.StatusBadRequest)
	}

	call(
		upload,
		http.MethodPost,
		files+"&exploration_id="+uuid.NewString(),
		body,
		http.StatusNotFound,
	)
	call(
		authClient{bearer: other, contentType: upload.contentType},
		http.MethodPost,
		files,
		body,
		http.StatusNotFound,
	)
	call(
		upload,
		http.MethodPost,
		files,
		body+"x",
		http.StatusRequestEntityTooLarge,
	)

	rec := call(upload, http.MethodPost, files, body, http.StatusOK)
	validateOpenAPIResponse(t, "POST "+path+"/{session_id}/files", rec)

	var result struct {
		Name string `json:"name"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))

	query := `{"kind":"duckdb","sql":"select team from ` + result.Name + `"}`
	data := call(user, http.MethodPost, session+"/sql", query, http.StatusOK)
	require.Contains(t, data.Body.String(), "private")

	second := create()
	failed := call(
		user,
		http.MethodPost,
		second+"/sql",
		query,
		http.StatusBadRequest,
	)
	require.NotContains(t, failed.Body.String(), "private")
	call(user, http.MethodDelete, session, "", http.StatusNoContent)
	call(upload, http.MethodPost, files, body, http.StatusNotFound)

	entries := call(user, http.MethodGet, history+"?q=csv", "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+history, entries)
	require.NotContains(t, entries.Body.String(), "private")

	var items []exploration.Execution

	require.NoError(t, json.Unmarshal(entries.Body.Bytes(), &items))
	require.NotEmpty(t, items)
	require.Equal(t, "file", string(items[0].Kind))
	require.Equal(t, "csv", items[0].Table)
	require.True(t, items[0].Available)
	call(
		upload,
		http.MethodPost,
		second+"/files?format=tsv",
		"team\nnew",
		http.StatusOK,
	)
}
