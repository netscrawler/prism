package http

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/artifact"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/testpostgres"
	"support_bot/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

// TestPostgresPublicDashboardVersions проверяет выбор версии, права и обход лимитов генерации.
func TestPostgresPublicDashboardVersions(t *testing.T) {
	t.Parallel()

	const (
		chartDSL = `{"schema_version":2,"nodes":[
			{"id":"csv","component":"snk.report","properties":{"formats":["csv"]}},
			{"id":"main","component":"snk.report","properties":{"formats":["html","csv"]}},
			{"id":"other","component":"snk.report","properties":{"formats":["html"]}}]}`
		csvDSL   = `{"schema_version":2,"nodes":[{"id":"csv","component":"snk.report","properties":{"formats":["csv"]}}]}`
		wantHTML = "<h1>Версия по умолчанию</h1>"
		hash     = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	path := t.TempDir()
	files := artifact.NewStore(pool, path, 1<<20)
	require.NoError(t, files.Prepare())

	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}

	author, report := uuid.New(), uuid.New()
	exec(
		`insert into accounts(id, login, source, role, ad_checked_at, object_guid)
		values ($1, 'publisher', 'ldap', 'admin', now(), $2)`,
		author,
		uuid.New(),
	)
	exec(
		`insert into reports(id, name, dsl, active) values ($1, 'dashboard', $2, true)`,
		report,
		chartDSL,
	)

	var secret [32]byte

	secret[0] = 81

	token := base64.RawURLEncoding.EncodeToString(secret[:])
	digest := sha256.Sum256(secret[:])
	exec(`insert into public_links(id, report_id, token_hash, author_id)
		values ($1, $2, $3, $4)`, uuid.New(), report, digest[:], author)

	generated := 0
	changeToDashboard := false
	setDSL := func(raw string) {
		t.Helper()

		exec(
			`update reports set dsl = $2, revision = revision + 1 where id = $1`,
			report,
			raw,
		)
	}

	svc := service.NewReport(
		pool,
		files,
		func(ctx context.Context, _ models.Report, admit runqueue.PublicAdmission) (models.Data, error) {
			generated++

			require.True(
				t,
				changeToDashboard,
				"генерация допустима только до смены ревизии",
			)
			setDSL(chartDSL)

			return models.Data{}, db.ExecTx(
				ctx,
				pool,
				func(q *sqlcgen.Queries) error {
					return admit(ctx, q)
				},
			)
		},
	)
	log := slog.New(slog.DiscardHandler)
	mux := New(
		&Config{},
		&web.Config{},
		handlers.NewHandler(svc, log),
		WebDeps{},
		log,
	).Router().
		Mux()
	client := "198.51.100.10:12345"

	get := func(value string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodGet,
			"/api/v1/public/report/"+value,
			nil,
		)

		req.RemoteAddr = client

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), token)
		require.NotContains(t, rec.Body.String(), path)

		return rec
	}
	publish := func(node, html, params string, defaults bool) uuid.UUID {
		t.Helper()

		run := uuid.New()
		require.NoError(
			t,
			files.PublishDashboard(ctx, sqlcgen.InsertDashboardVersionParams{
				ReportID:     pgtype.UUID{Bytes: report, Valid: true},
				NodeID:       node,
				RunID:        pgtype.UUID{Bytes: run, Valid: true},
				Params:       []byte(params),
				ScriptHashes: []string{hash},
				ClickMap:     []byte("{}"),
				Defaults:     defaults,
			}, []byte(html)),
		)

		return run
	}

	publish("other", "<h1>Второй узел</h1>", "{}", true)
	require.Contains(
		t,
		get(token, http.StatusNotFound).Body.String(),
		`"error":"no_version"`,
	)
	publish("main", "<h1>Старая версия</h1>", `{"region":"msk"}`, true)

	latest := publish("main", wantHTML, `{"region":"msk"}`, true)
	publish("main", "<h1>Новая ручная версия</h1>", `{"region":"spb"}`, false)
	publish("other", "<h1>Новая версия второго узла</h1>", "{}", true)

	for range 21 {
		rec := get(token, http.StatusOK)
		require.Equal(t, wantHTML, rec.Body.String())
		require.Equal(t, "text/html", rec.Header().Get("Content-Type"))
		require.Equal(t, "inline", rec.Header().Get("Content-Disposition"))
		require.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
		require.Contains(
			t,
			rec.Header().Get("Content-Security-Policy"),
			"script-src '"+hash+"'",
		)
	}

	require.Zero(t, generated)

	setDSL(csvDSL)

	changeToDashboard = true

	require.Equal(t, wantHTML, get(token, http.StatusOK).Body.String())
	require.Equal(t, 1, generated)

	changeToDashboard = false
	client = "198.51.100.11:12345"

	for range 20 {
		get("invalid-id", http.StatusNotFound)
	}

	get(
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		http.StatusTooManyRequests,
	)
	setDSL(csvDSL)
	require.NotEmpty(
		t,
		get(token, http.StatusTooManyRequests).Header().Get("Retry-After"),
	)
	setDSL(chartDSL)
	require.Equal(t, wantHTML, get(token, http.StatusOK).Body.String())

	exec(`update reports set active = false where id = $1`, report)
	get(token, http.StatusGone)
	exec(`update reports set active = true where id = $1`, report)
	exec(
		`update accounts set ad_checked_at = now() - interval '25 hours' where id = $1`,
		author,
	)
	get(token, http.StatusServiceUnavailable)
	exec(`update accounts set ad_checked_at = now() where id = $1`, author)

	require.NoError(
		t,
		os.Remove(
			filepath.Join(
				path,
				"dashboards",
				report.String(),
				"main",
				latest.String()+".html",
			),
		),
	)
	require.Contains(
		t,
		get(token, http.StatusNotFound).Body.String(),
		`"error":"no_version"`,
	)

	exec(`update accounts set disabled = true where id = $1`, author)
	get(token, http.StatusGone)
	require.Equal(t, 1, generated)
}
