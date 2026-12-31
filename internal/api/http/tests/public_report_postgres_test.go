package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/testpostgres"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPublicReportAccessAndLimits(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	author, report, link := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into accounts(id, login, source, role, ad_checked_at, object_guid)
		values ($1, 'publisher', 'ldap', 'admin', now(), $2)`,
		author,
		uuid.New(),
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `insert into reports(id, name, dsl, active)
		values ($1, 'sensitive-title', '{"schema_version":2,"nodes":[{"id":"out","component":"snk.report","properties":{"formats":["csv"]}}]}', true)`, report)
	require.NoError(t, err)

	var token [32]byte

	token[0] = 81

	hash := sha256.Sum256(token[:])
	legacyToken := [32]byte{82}
	legacyHash := sha256.Sum256(legacyToken[:])

	_, err = pool.Exec(
		ctx,
		`insert into public_links(id, report_id, token_hash, author_id, author_login,legacy,outputs)
		values ($1, $2, $3, $4, null,false,'[{"node_id":"out","format":"csv"}]'), ($5, $2, $6, null, 'system:operator',true,'[{"node_id":"out","format":"csv"}]')`,
		link,
		report,
		hash[:],
		author,
		uuid.New(),
		legacyHash[:],
	)
	require.NoError(t, err)

	update := func(query string, id uuid.UUID) {
		t.Helper()

		_, err := pool.Exec(ctx, query, id)
		require.NoError(t, err)
	}
	generated := 0

	var beforeResponse func()

	log := slog.New(slog.DiscardHandler)
	svc := service.NewReport(
		pool,
		nil,
		func(_ context.Context, _ models.Report, _ runqueue.PublicAdmission) (models.Data, error) {
			generated++

			if beforeResponse != nil {
				beforeResponse()
			}

			return models.Data{
				FileName: "report.csv",
				Data:     bytes.NewBufferString("output"),
			}, nil
		},
	)
	router := http2.New(
		&http2.Config{},
		&web.Config{},
		handlers.NewHandler(svc, log),
		http2.WebDeps{},
		log,
	).Router().
		Mux()
	call := func(value string, want int) *httptest.ResponseRecorder {
		t.Helper()

		rec := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/public/report/"+value,
			http.NoBody,
		)
		router.ServeHTTP(rec, request)
		require.Equal(t, want, rec.Code)
		require.NotContains(t, rec.Body.String(), "sensitive-title")
		require.NotContains(t, rec.Body.String(), "schema_version")

		return rec
	}
	encoded := base64.RawURLEncoding.EncodeToString(token[:])

	call(uuid.NewString(), http.StatusNotFound)
	call(strings.TrimSuffix(encoded, "A")+"B", http.StatusNotFound)
	call(strings.Repeat("A", 43), http.StatusNotFound)

	update(
		`update accounts set ad_checked_at = now() - interval '25 hours' where id = $1`,
		author,
	)
	call(encoded+"?download=csv", http.StatusServiceUnavailable)
	update(`update accounts set ad_checked_at = now() where id = $1`, author)
	update(`update reports set active = false where id = $1`, report)

	view := call(encoded, http.StatusOK)
	require.Contains(t, view.Body.String(), `href="?download=csv"`)
	require.Contains(t, view.Body.String(), `src="?content=html#prism-phone"`)
	require.NotContains(t, view.Body.String(), encoded)
	require.Equal(t, "no-referrer", view.Header().Get(httplib.ReferrerPolicy))
	call(encoded+"?download=csv&download=pdf", http.StatusNotFound)
	call(encoded+"?download=html", http.StatusNotFound)
	call(encoded+"?download=csv", http.StatusOK)
	update(`update reports set active = true where id = $1`, report)
	update(
		`update public_links set expires_at = now() - interval '1 minute' where id = $1`,
		link,
	)
	call(encoded+"?download=csv", http.StatusGone)
	update(`update public_links set expires_at = null where id = $1`, link)
	require.Equal(t, 1, generated)

	for range 8 {
		require.Equal(
			t,
			"output",
			call(encoded+"?download=csv", http.StatusOK).Body.String(),
		)
	}

	beforeResponse = func() { update(`update reports set active = false where id = $1`, report) }

	call(encoded+"?download=csv", http.StatusOK)
	require.Equal(t, 10, generated)

	beforeResponse = nil

	update(`update reports set active = true where id = $1`, report)
	require.NotEmpty(
		t,
		call(
			encoded+"?download=csv",
			http.StatusTooManyRequests,
		).Header().
			Get(httplib.RetryAfter),
	)

	update(`update accounts set disabled = true where id = $1`, author)
	call(encoded+"?download=csv", http.StatusGone)
	update(`update accounts set disabled = false where id = $1`, author)
	call(encoded+"?download=csv", http.StatusGone)

	// Ранее выданные ссылки системного автора не привязаны к учётной записи.
	legacy := base64.RawURLEncoding.EncodeToString(legacyToken[:])
	require.Equal(t, "output", call(legacy, http.StatusOK).Body.String())

	update(`update reports set dsl = '{"schema_version":2,"nodes":[
 {"id":"out","component":"snk.report","properties":{"formats":["pdf","csv"]}}
 ]}',revision=revision+1 where id=$1`, report)
	call(legacy+"?download=pdf", http.StatusNotFound)
	call(legacy+"?content=html", http.StatusNotFound)
	require.Equal(t, "output", call(legacy, http.StatusOK).Body.String())

	update(`delete from reports where id = $1`, report)
	call(encoded+"?download=csv", http.StatusGone)
	call(legacy, http.StatusGone)

	var reason string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select revoke_reason from public_links where id = $1`, link).
			Scan(&reason),
	)
	require.Equal(t, "author_access_revoked", reason)
}
