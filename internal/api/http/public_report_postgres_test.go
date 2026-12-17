package http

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

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/testpostgres"
	"support_bot/internal/web"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPublicReportAccessAndLimits(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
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
		values ($1, 'sensitive-title', '{"schema_version":2}', true)`, report)
	require.NoError(t, err)

	var token [32]byte

	token[0] = 81

	hash := sha256.Sum256(token[:])
	legacyToken := [32]byte{82}
	legacyHash := sha256.Sum256(legacyToken[:])

	_, err = pool.Exec(
		ctx,
		`insert into public_links(id, report_id, token_hash, author_id, author_login)
		values ($1, $2, $3, $4, null), ($5, $2, $6, null, 'system:operator')`,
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
	router := New(
		&Config{},
		&web.Config{},
		handlers.NewHandler(svc, log),
		WebDeps{},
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
	call(encoded, http.StatusServiceUnavailable)
	update(`update accounts set ad_checked_at = now() where id = $1`, author)
	update(`update reports set active = false where id = $1`, report)
	call(encoded, http.StatusGone)
	update(`update reports set active = true where id = $1`, report)
	update(
		`update public_links set expires_at = now() - interval '1 minute' where id = $1`,
		link,
	)
	call(encoded, http.StatusGone)
	update(`update public_links set expires_at = null where id = $1`, link)
	require.Zero(t, generated)

	for range 9 {
		require.Equal(t, "output", call(encoded, http.StatusOK).Body.String())
	}

	beforeResponse = func() { update(`update reports set active = false where id = $1`, report) }

	call(encoded, http.StatusGone)
	require.Equal(t, 10, generated)

	beforeResponse = nil

	update(`update reports set active = true where id = $1`, report)
	require.NotEmpty(
		t,
		call(encoded, http.StatusTooManyRequests).Header().Get("Retry-After"),
	)

	update(`update accounts set disabled = true where id = $1`, author)
	call(encoded, http.StatusGone)
	update(`update accounts set disabled = false where id = $1`, author)
	call(encoded, http.StatusGone)

	// Ранее выданные ссылки системного автора не привязаны к учётной записи.
	legacy := base64.RawURLEncoding.EncodeToString(legacyToken[:])
	require.Equal(t, "output", call(legacy, http.StatusOK).Body.String())

	update(`delete from reports where id = $1`, report)
	call(encoded, http.StatusGone)
	call(legacy, http.StatusGone)

	var reason string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select revoke_reason from public_links where id = $1`, link).
			Scan(&reason),
	)
	require.Equal(t, "author_access_revoked", reason)
}
