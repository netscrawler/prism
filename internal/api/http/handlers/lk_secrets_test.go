package handlers

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSecretsDecodeErrorOmitsBody(t *testing.T) {
	h := NewSecretsHandler(nil, nil, 1024, slog.New(slog.DiscardHandler))

	for _, route := range []struct {
		method string
		handle http.HandlerFunc
	}{
		{http.MethodPost, h.Create},
		{http.MethodPut, h.Update},
	} {
		t.Run(route.method, func(t *testing.T) {
			req := httptest.NewRequest(
				route.method,
				"/api/v1/lk/secrets",
				strings.NewReader(`{"unexpected-sensitive-content":"abc"}`),
			)
			req.Header.Set("Content-Type", "application/json")

			res := httptest.NewRecorder()
			route.handle.ServeHTTP(res, req)

			require.Equal(t, http.StatusBadRequest, res.Code)
			require.Contains(t, res.Body.String(), "unknown_field")
			require.NotContains(
				t,
				res.Body.String(),
				"unexpected-sensitive-content",
			)
		})
	}
}
