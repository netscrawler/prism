package tests

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/stretchr/testify/require"
)

func TestPostgresCompletion(t *testing.T) {
	const (
		path = "/api/v1/editor/postgres/completions"
		body = `{"connection":"pg","query":"SEL","cursor":3}`
	)

	f, _ := newPreviewWithDSN(
		t,
		secret.String(os.Getenv("PRISM_TEST_DATABASE_URL")),
	)
	editor, token := f.account(t, auth.RoleEditor)
	call := func(input string, status int) string {
		t.Helper()

		r := httptest.NewRequest(
			http.MethodPost,
			path,
			strings.NewReader(input),
		)
		r.Header.Set(httplib.Authorization, "Bearer "+token)
		r.Header.Set(httplib.ContentType, "application/json")

		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		validateOpenAPIResponse(t, "POST "+path, w)
		require.NotContains(t, w.Body.String(), "private_sql")
		require.NotContains(
			t,
			w.Body.String(),
			os.Getenv("PRISM_TEST_DATABASE_URL"),
		)

		return w.Body.String()
	}
	require.Contains(t, call(body, http.StatusOK), `"insert":"SELECT"`)
	call(strings.Replace(body, "pg", "web", 1), http.StatusNotFound)
	call(strings.Replace(body, "SEL", "💡", 1), http.StatusUnprocessableEntity)
	call(
		`{"query":"private_sql","connection":"pg"}`,
		http.StatusUnprocessableEntity,
	)
	call(`{"private_sql":true}`, http.StatusBadRequest)
	call(strings.Repeat("x", 4097), http.StatusRequestEntityTooLarge)

	_, err := f.pool.Exec(
		t.Context(),
		"update source_access set everyone_mask=0 where name='pg'",
	)
	require.NoError(t, err)
	call(body, http.StatusNotFound)

	_, err = f.pool.Exec(
		t.Context(),
		"update accounts set role='viewer' where id=$1",
		editor,
	)
	require.NoError(t, err)
	call(body, http.StatusForbidden)
}

func TestCompletionBodyLimit(t *testing.T) {
	// Даже при общем лимите 10 МиБ объём данных для сканера ограничен.
	handler := new(handlers.EditorContractsHandler).CompletePostgres(
		nil,
		10<<20,
		slog.New(slog.DiscardHandler),
	)
	req := httptest.NewRequest(
		http.MethodPost,
		"/",
		strings.NewReader(strings.Repeat("x", (256<<10)+1)),
	)
	req.Header.Set(httplib.ContentType, "application/json")

	rec := httptest.NewRecorder()
	handler(rec, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
}
