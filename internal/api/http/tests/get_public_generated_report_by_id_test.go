package tests

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
)

// fakeProvider возвращает заданную ошибку в тестах отчётов.
type fakeProvider struct {
	// err ошибка, возвращаемая тестовым поставщиком.
	err error
}

// GenerateReport возвращает результат генерации отчёта.
func (f fakeProvider) GenerateReport(
	context.Context,
	[32]byte,
	service.PublicRequest,
	func() error,
) (service.PublicReport, error) {
	return service.PublicReport{}, f.err
}

// TestGetGeneratedReportByToken_Errors проверяет HTTP-ошибки при получении публичного отчёта.
func TestGetGeneratedReportByToken_Errors(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// err — ошибка для проверки.
		err error
		// want — ожидаемый результат сценария.
		want int
	}{
		{"expired", models.ErrLinkExpired, http.StatusGone},
		{"not found", models.ErrNotFound, http.StatusNotFound},
		{"queue full", runqueue.ErrQueueFull, http.StatusTooManyRequests},
		{"run timeout", runqueue.ErrRunTimeout, http.StatusGatewayTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := handlers.NewHandler(
				fakeProvider{err: tt.err},
				slog.New(slog.DiscardHandler),
			)
			r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			r.SetPathValue(
				common.PathToken,
				"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
			)

			w := httptest.NewRecorder()

			h.GetGeneratedReportByToken(nil).ServeHTTP(w, r)

			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

// TestGetGeneratedReportByToken_ErrorBody проверяет тело ошибки публичного отчёта.
func TestGetGeneratedReportByToken_ErrorBody(t *testing.T) {
	h := handlers.NewHandler(
		fakeProvider{err: models.ErrNotFound},
		slog.New(slog.DiscardHandler),
	)
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	r = r.WithContext(httplib.WithRequestID(r.Context(), "rid-1"))
	r.SetPathValue(
		common.PathToken,
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	)

	w := httptest.NewRecorder()

	h.GetGeneratedReportByToken(nil).ServeHTTP(w, r)

	var body httplib.HTTPError

	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if body.Code != http.StatusNotFound || body.Kind != "not_found" ||
		body.RequestID != "rid-1" || body.Message == "" {
		t.Fatalf("body = %+v", body)
	}
}
