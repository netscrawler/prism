package tests

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

// TestLDAPTombstoneHandlers проверяет формат списка и снятие запрета через HTTP.
func TestLDAPTombstoneHandlers(t *testing.T) {
	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	handler := handlers.NewUsersHandler(
		auth.NewAdmin(pool),
		nil,
		1024,
		slog.Default(),
	)
	id := uuid.New()
	guid := uuid.New()
	deletedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	pool.ExpectQuery("select count\\(\\*\\) from ldap_tombstones").
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
	pool.ExpectQuery("from ldap_tombstones").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "object_guid", "login", "deleted_at", "deleted_by",
		}).AddRow(
			pgtype.UUID{Bytes: id, Valid: true},
			pgtype.UUID{Bytes: guid, Valid: true},
			"ivanov", pgtype.Timestamptz{Time: deletedAt, Valid: true}, pgtype.UUID{},
		),
		)

	listReq := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/ldap-tombstones",
		http.NoBody,
	)
	listRec := httptest.NewRecorder()
	handler.ListLDAPTombstones(listRec, listReq)
	require.Equal(t, http.StatusOK, listRec.Code)
	require.Contains(t, listRec.Body.String(), guid.String())

	actorID := uuid.New()
	ctx := audit.WithActor(t.Context(), audit.Actor{
		ID: actorID, Login: "admin", Method: audit.MethodSession,
	})

	pool.ExpectBegin()
	pool.ExpectExec("delete from ldap_tombstones where id").
		WithArgs(pgtype.UUID{Bytes: id, Valid: true}).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec("insert into audit_events").WithArgs(anyArgs(10)...).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	deleteReq := httptest.NewRequest(http.MethodDelete,
		"/api/v1/ldap-tombstones/"+id.String(), http.NoBody).WithContext(ctx)
	deleteReq.SetPathValue(common.PathID, id.String())

	deleteRec := httptest.NewRecorder()
	handler.DeleteLDAPTombstone(deleteRec, deleteReq)
	require.Equal(t, http.StatusNoContent, deleteRec.Code)
	require.NoError(t, pool.ExpectationsWereMet())
}
