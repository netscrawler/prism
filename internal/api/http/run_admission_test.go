package http

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/lk"

	"github.com/stretchr/testify/require"
)

func TestPublicReportRejectsWhenExecutorUnavailable(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	ready := false
	server := New(
		&Config{},
		&lk.Config{},
		handlers.NewHandler(nil, log),
		LKDeps{
			RunReady: func() bool { return ready },
		},
		log,
	)
	router := server.Router().Mux()

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/public/report/invalid-id",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, request)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Contains(t, rec.Body.String(), "executor_unavailable")

	ready = true
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, request)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
