package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestConnectionsDecodeDoesNotEchoUnknownField(t *testing.T) {
	t.Parallel()

	const secretValue = "private-example-token"

	h := connectionsFixture(t)
	req := httptest.NewRequest(
		http.MethodPut,
		"/",
		strings.NewReader(`{"`+secretValue+`":""}`),
	)
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("connection_id", uuid.NewString())

	rec := httptest.NewRecorder()
	h.Update(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"error":"unknown_field"`)
	require.NotContains(t, rec.Body.String(), secretValue)
}

func TestConnectionDependencyErrorKeepsRequestID(t *testing.T) {
	t.Parallel()

	reportID, connectionID := uuid.New(), uuid.New()
	req := httptest.NewRequest(http.MethodDelete, "/", http.NoBody)

	req = req.WithContext(httplib.WithRequestID(req.Context(), "request-1"))

	rec := httptest.NewRecorder()
	connectionError(nil, req, connectionID, &connection.InUseError{
		Usage:       []connection.Usage{{ReportID: reportID}},
		Connections: []uuid.UUID{connectionID},
	}).WriteCtx(rec, req)
	require.Equal(t, http.StatusConflict, rec.Code)

	var body httplib.HTTPError

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "request-1", body.RequestID)
	require.Equal(t, "resource_in_use", body.Kind)
	require.Equal(t, []httplib.Dependency{
		{Type: "report", ID: reportID}, {Type: "connection", ID: connectionID},
	}, body.Dependencies)
}

func connectionsFixture(
	t *testing.T,
) *ConnectionsHandler {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(0), false))

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(
		t.Context(),
		sqlcgen.New(pool),
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, pool.ExpectationsWereMet())

	return NewConnectionsHandler(
		connection.NewService(source, pool, nil),
		auth.NewConnectionCheckLimiter(),
		1024,
		log,
	)
}
