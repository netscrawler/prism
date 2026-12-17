package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/web"

	"github.com/stretchr/testify/require"
)

type unavailableReportProvider struct{}

func (unavailableReportProvider) GenerateReport(
	context.Context,
	[32]byte,
	func() error,
) (service.PublicReport, error) {
	return service.PublicReport{}, runqueue.ErrExecutorUnavailable
}

func TestPublicReportLimitsTrustedClientIPBeforeLookup(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	server := New(
		&Config{},
		&web.Config{},
		handlers.NewHandler(notFoundProvider{}, log),
		WebDeps{
			Trusted: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		},
		log,
	)

	call := func(client string, want int) *httptest.ResponseRecorder {
		t.Helper()

		rec := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/public/report/invalid-id",
			http.NoBody,
		)

		request.RemoteAddr = "192.0.2.1:1234"
		request.Header.Set("X-Forwarded-For", client)
		server.Router().Mux().ServeHTTP(rec, request)
		require.Equal(t, want, rec.Code)

		return rec
	}

	for range 20 {
		call("2001:db8::1", http.StatusNotFound)
	}

	require.NotEmpty(
		t,
		call(
			"2001:db8::1",
			http.StatusTooManyRequests,
		).Header().
			Get("Retry-After"),
	)
	call("2001:db8::2", http.StatusNotFound)
}

func TestPublicReportRejectsWhenExecutorUnavailable(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	server := New(
		&Config{}, &web.Config{},
		handlers.NewHandler(unavailableReportProvider{}, log),
		WebDeps{}, log,
	)

	for token, status := range map[string]int{
		"invalid-id": http.StatusNotFound,
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA": http.StatusServiceUnavailable,
	} {
		rec := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/public/report/"+token,
			http.NoBody,
		)
		server.Router().Mux().ServeHTTP(rec, request)
		require.Equal(t, status, rec.Code)
	}
}
