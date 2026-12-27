package tests

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestConnectionChecksShareAccountLimit(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	t.Cleanup(server.Close)

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(0), false))

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(t.Context(), sqlcgen.New(pool), nil)
	require.NoError(t, err)

	svc := connection.NewService(source, pool, nil)
	id := uuid.New()
	idArg := pgtype.UUID{Bytes: id, Valid: true}
	h := handlers.NewConnectionsHandler(
		svc,
		auth.NewConnectionCheckLimiter(),
		1024,
		log,
	)
	accountID := uuid.New()
	base := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: accountID},
	)
	ctx := audit.WithActor(
		base,
		audit.Actor{ID: accountID, Login: "admin", Method: audit.MethodToken},
	)

	body := fmt.Sprintf(
		`{"name":"fixture","kind":"http","properties":{"base_url":%q}}`,
		server.URL,
	)
	for i := range 11 {
		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodPost,
			"/",
			strings.NewReader(body),
		)
		req.Header.Set(httplib.ContentType, "application/json")
		req.SetPathValue(common.PathConnectionID, id.String())

		if i < 10 {
			key := ""
			if i%2 == 1 {
				key = id.String()

				pool.ExpectQuery("ListManagedConnections").
					WithArgs(pgxmock.AnyArg(), idArg, "", false).
					WillReturnRows(pgxmock.NewRows([]string{
						"id",
						"name",
						"kind",
						"properties",
						"secrets",
						"revision",
						"updated_at",
						"updated_by_id",
						"updated_by_login", "http_secret_name",
						"mask",
						"can_manage",
						"link_allowed", "credential_id",
					}).AddRow(idArg, "fixture", "http",
						[]byte(
							fmt.Sprintf(`{"base_url":%q}`, server.URL),
						), []byte(nil), int64(1),
						pgtype.Timestamptz{}, pgtype.UUID{}, "admin", (*string)(nil), int32(7), true, true, pgtype.UUID{}),
					)
			} else {
				pool.ExpectQuery("LockConnectionEditor").
					WithArgs(pgxmock.AnyArg()).
					WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgtype.UUID{Bytes: accountID, Valid: true}))
			}

			pool.ExpectExec("InsertAuditEvent").WithArgs(
				pgtype.UUID{Bytes: accountID, Valid: true},
				"admin", pgxmock.AnyArg(), "token", "connection.test",
				"connection", key, "success", pgxmock.AnyArg(), "",
			).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
		}

		rec := httptest.NewRecorder()
		if i%2 == 0 {
			h.TestUnsaved(rec, req)
		} else {
			h.TestSaved(rec, req)
		}

		if i < 10 {
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"ok":true`)

			continue
		}

		require.Equal(t, http.StatusTooManyRequests, rec.Code)

		retry, err := strconv.Atoi(rec.Header().Get(httplib.RetryAfter))
		require.NoError(t, err)
		require.GreaterOrEqual(t, retry, 1)
		require.LessOrEqual(t, retry, 60)
	}

	require.EqualValues(t, 10, calls.Load())
	require.NoError(t, pool.ExpectationsWereMet())
}
