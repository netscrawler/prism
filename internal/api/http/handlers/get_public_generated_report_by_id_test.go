package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
)

// fakeProvider возвращает заданную ошибку в тестах отчётов.
type fakeProvider struct {
	// err ошибка, возвращаемая тестовым поставщиком.
	err error
}

// GenerateReport возвращает результат генерации отчёта.
func (f fakeProvider) GenerateReport(
	context.Context,
	string,
) (models.Data, error) {
	return models.Data{}, f.err
}

// TestGetGeneratedReportByID_Errors проверяет HTTP-ошибки при получении публичного отчёта.
func TestGetGeneratedReportByID_Errors(t *testing.T) {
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(
				fakeProvider{err: tt.err},
				slog.New(slog.DiscardHandler),
			)
			r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			r.SetPathValue("report_id", "123e4567-e89b-42d3-a456-426614174000")

			w := httptest.NewRecorder()

			h.GetGeneratedReportByID(w, r)

			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

// TestGetGeneratedReportByID_ErrorBody проверяет тело ошибки публичного отчёта.
func TestGetGeneratedReportByID_ErrorBody(t *testing.T) {
	h := NewHandler(
		fakeProvider{err: models.ErrNotFound},
		slog.New(slog.DiscardHandler),
	)
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	r = r.WithContext(httplib.WithRequestID(r.Context(), "rid-1"))
	r.SetPathValue("report_id", "123e4567-e89b-42d3-a456-426614174000")

	w := httptest.NewRecorder()

	h.GetGeneratedReportByID(w, r)

	var body httplib.HTTPError

	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if body.Code != http.StatusNotFound || body.Kind != "not_found" ||
		body.RequestID != "rid-1" || body.Message == "" {
		t.Fatalf("body = %+v", body)
	}
}
