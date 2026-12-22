package tests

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

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/artifact"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/testpostgres"
	"prism/internal/web"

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
	pool := testpostgres.NewPool(t, testMigrations)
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
	exec(
		`insert into public_links(id, report_id, token_hash, author_id,legacy,outputs)
  values ($1, $2, $3, $4,true,'[{"node_id":"main","format":"html"}]')`,
		uuid.New(),
		report,
		digest[:],
		author,
	)

	generated := 0

	var exportErr error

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
		func(ctx context.Context, selected models.Report, admit runqueue.PublicAdmission) (models.Data, error) {
			generated++

			require.Len(t, selected.PublicOutputs, 1)

			output := selected.PublicOutputs[0]
			if output.Format == "csv" {
				require.Equal(t, "csv", output.NodeID)
			} else {
				require.Equal(t, "main", output.NodeID)
				require.Equal(t, "html", string(output.Format))
			}

			err := db.ExecTx(
				ctx,
				pool,
				func(q *sqlcgen.Queries) error {
					return admit(ctx, q)
				},
			)
			if err != nil {
				return models.Data{}, err
			}

			if output.Format == "csv" {
				exec(
					`update public_links set revoked_at=now() where report_id=$1 and not legacy`,
					report,
				)
			}

			return models.NewArtifactData(
				output.Format,
				"report."+string(output.Format),
				[]byte("calculated"),
			), exportErr
		},
	)
	log := slog.New(slog.DiscardHandler)
	mux := http2.New(
		&http2.Config{},
		&web.Config{},
		handlers.NewHandler(svc, log),
		http2.WebDeps{},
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

	newSecret := [32]byte{94}
	newToken := base64.RawURLEncoding.EncodeToString(newSecret[:])
	newHash := sha256.Sum256(newSecret[:])
	exec(`insert into public_links(id,report_id,token_hash,author_id,outputs)
 values ($1,$2,$3,$4,'[{"node_id":"main","format":"html"},{"node_id":"csv","format":"csv"}]')`, uuid.New(), report, newHash[:], author)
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
		require.Equal(t, "text/html", rec.Header().Get(httplib.ContentType))
		require.Equal(t, "inline", rec.Header().Get(httplib.ContentDisposition))
		require.Equal(
			t,
			"no-referrer",
			rec.Header().Get(httplib.ReferrerPolicy),
		)
		require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))
		require.Equal(
			t,
			"nosniff",
			rec.Header().Get(httplib.XContentTypeOptions),
		)
		require.Contains(
			t,
			rec.Header().Get(httplib.ContentSecurityPolicy),
			"script-src '"+hash+"'",
		)
	}

	require.Zero(t, generated)

	setDSL(csvDSL)

	get(token, http.StatusNotFound)
	require.Zero(t, generated)

	client = "198.51.100.11:12345"

	for range 20 {
		get("invalid-id", http.StatusNotFound)
	}

	get(
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		http.StatusTooManyRequests,
	)
	require.NotEmpty(
		t,
		get(
			newToken+"?download=csv",
			http.StatusTooManyRequests,
		).Header().
			Get(httplib.RetryAfter),
	)
	setDSL(chartDSL)
	require.Equal(t, wantHTML, get(token, http.StatusOK).Body.String())

	exec(`update reports set active = false where id = $1`, report)
	require.Equal(t, wantHTML, get(token, http.StatusOK).Body.String())
	require.Equal(
		t,
		wantHTML,
		get(newToken+"?content=html", http.StatusOK).Body.String(),
	)

	attachment := get(newToken+"?download=html", http.StatusOK)
	require.Equal(t, wantHTML, attachment.Body.String())
	require.Contains(
		t,
		attachment.Header().Get(httplib.ContentDisposition),
		"attachment",
	)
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

	client = "198.51.100.12:12345"

	require.Equal(
		t,
		"calculated",
		get(newToken+"?content=html", http.StatusOK).Body.String(),
	)

	denied := get(newToken+"?download=csv", http.StatusGone)
	require.NotContains(t, denied.Body.String(), "calculated")
	get(newToken, http.StatusGone)
	get(newToken+"?content=html", http.StatusGone)
	exec(
		`update public_links set revoked_at=null where report_id=$1 and not legacy`,
		report,
	)

	exportErr = models.ErrNotFound

	get(newToken+"?download=csv", http.StatusGone)
	exec(`update accounts set disabled = true where id = $1`, author)
	get(token, http.StatusGone)
	require.Equal(t, 3, generated)
}
