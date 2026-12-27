package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestUnsavedCheckAuditsCanceledRequestWithoutSecrets(t *testing.T) {
	t.Parallel()

	const token = "private-fixture-token"

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	probe := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get(
				httplib.Authorization,
			); got != "Bearer "+token {
				t.Errorf("unexpected authorization header")
			}

			cancel()
			<-r.Context().Done()
		}),
	)
	t.Cleanup(probe.Close)

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(0), false))

	source, err := NewProvider(
		t.Context(),
		sqlcgen.New(pool),
		nil,
	)
	require.NoError(t, err)

	svc := NewService(source, pool, nil)
	id := uuid.New()

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: id, Login: "admin", Method: audit.MethodToken},
	)

	pool.ExpectQuery("LockConnectionEditor").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgtype.UUID{Bytes: id, Valid: true}))
	pool.ExpectExec("InsertAuditEvent").WithArgs(
		pgtype.UUID{Bytes: id, Valid: true},
		"admin", pgxmock.AnyArg(), "token", "connection.test", "connection", "",
		"failed", mutationBytes(func(data []byte) {
			var details map[string]any

			require.NotContains(t, string(data), token)
			require.NotContains(t, string(data), probe.URL)
			require.NoError(t, json.Unmarshal(data, &details))
			require.Equal(t, "http", details["kind"])
			require.Equal(t, "timeout", details["code"])
			require.Contains(t, details, "latency_ms")
		}), "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))

	result, err := svc.TestUnsaved(ctx, WriteInput{
		Name: "fixture",
		Kind: HTTP,
		Properties: map[string]json.RawMessage{
			"base_url": json.RawMessage(fmt.Sprintf("%q", probe.URL)),
			"auth":     json.RawMessage(`"bearer"`),
		},
		Secrets: map[string]json.RawMessage{
			"token": json.RawMessage(`"` + token + `"`),
		},
	})
	require.NoError(t, err)
	require.Equal(t, ErrCheckTimeout, result.Code)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestCredentialDenied(t *testing.T) {
	t.Parallel()

	ctx, _, pool, _ := mutationFixture(t, nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	for _, expected := range []error{ErrForbidden, ErrNotFound} {
		pool.ExpectQuery("LockHTTPCredential").WithArgs(id, "").WillReturnRows(
			pgxmock.NewRows([]string{"id", "name", "host", "value"}).
				AddRow(id, "fixture", "a", ""),
		)
		pool.ExpectQuery("CanUseReportSource").
			WithArgs(id, connectionActor(ctx)).
			WillReturnRows(
				pgxmock.NewRows([]string{"allowed"}).AddRow(false))

		metadata := pgxmock.NewRows(
			[]string{
				"id",
				"name",
				"host",
				"revision",
				"updated_at",
				"updated_by_id",
				"updated_by_login",
				"mask",
				"can_manage",
			},
		)
		if errors.Is(expected, ErrForbidden) {
			metadata.AddRow(
				id,
				"fixture",
				"a",
				int64(1),
				pgtype.Timestamptz{},
				pgtype.UUID{},
				"admin",
				int32(1),
				false,
			)
		}

		pool.ExpectQuery("GetSecretMetadata").
			WithArgs(connectionActor(ctx), id).
			WillReturnRows(metadata)

		_, err := lockCredential(
			ctx,
			sqlcgen.New(pool),
			&HTTPCredential{Action: "use", ID: uuid.UUID(id.Bytes)},
			"",
		)
		require.ErrorIs(t, err, expected)
	}

	require.NoError(t, pool.ExpectationsWereMet())
}

func TestDeletedConnectionBeforeProbe(t *testing.T) {
	t.Parallel()

	ctx, _, pool, _ := mutationFixture(t, nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	pool.ExpectQuery("LockConnectionByID").
		WithArgs(id).
		WillReturnError(pgx.ErrNoRows)
	require.ErrorIs(
		t,
		checkProbeAccess(ctx, sqlcgen.New(pool), Entry{ID: id}),
		ErrNotFound,
	)
	require.NoError(t, pool.ExpectationsWereMet())
}
