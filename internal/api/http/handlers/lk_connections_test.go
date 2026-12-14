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

func TestConnectionsListProjectsConfigSecrets(t *testing.T) {
	t.Parallel()

	const secretValue = "private-example-token"

	h := connectionsFixture(t, true, []connection.Entry{
		{
			Name: "service",
			Kind: connection.Grafana,
			Config: connection.GrafanaConfig{
				URL:   "https://grafana.example",
				Token: secretValue,
			},
		},
	})

	req := httptest.NewRequest(
		http.MethodGet,
		"/?kind=grafana&q=SERVICE&limit=1&offset=0",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	h.List(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), secretValue)

	var result httplib.List[connectionResponse]

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, 1, result.Total)
	require.Len(t, result.Items, 1)
	require.NotEqual(t, uuid.Nil, result.Items[0].ID)
	require.Equal(t, connection.ConfigMode, result.Items[0].Source)
	require.True(t, result.Items[0].Secrets["token"])
	require.NotContains(t, rec.Body.String(), `"revision"`)
}

func TestConnectionsConfigMutationsBlockBeforeParsing(t *testing.T) {
	t.Parallel()

	h := connectionsFixture(t, true, nil)
	handlers := map[string]http.HandlerFunc{
		http.MethodPost:   h.Create,
		http.MethodPut:    h.Update,
		http.MethodDelete: h.Delete,
	}

	for method, handler := range handlers {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(
				method,
				"/",
				strings.NewReader("invalid JSON"),
			)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, http.StatusConflict, rec.Code)
			require.Contains(
				t,
				rec.Body.String(),
				`"error":"managed_by_config"`,
			)
		})
	}
}

func TestConnectionsDecodeDoesNotEchoUnknownField(t *testing.T) {
	t.Parallel()

	const secretValue = "private-example-token"

	h := connectionsFixture(t, false, nil)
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
	configMode bool,
	entries []connection.Entry,
) *ConnectionsHandler {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	var total int64

	if !configMode {
		total = 1
	}

	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(total, false))

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(
		t.Context(),
		entries,
		sqlcgen.New(pool),
		nil,
		log,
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
