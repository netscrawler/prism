package httplib

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// TestHTTPError_Error_ReturnsMessage проверяет текст метода Error.
func TestHTTPError_Error_ReturnsMessage(t *testing.T) {
	err := NewHTTPError(400, "bad_request", "bad input")

	if got := err.Error(); got != "bad input" {
		t.Fatalf("got %q, want %q", got, "bad input")
	}
}

// TestHTTPError_WriteCtx_SetsStatusAndJSONBody проверяет код и JSON-тело HTTP-ошибки.
func TestHTTPError_WriteCtx_SetsStatusAndJSONBody(t *testing.T) {
	err := NewHTTPError(404, "not_found", "not found")

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	req = req.WithContext(WithRequestID(req.Context(), "rid-1"))

	rec := httptest.NewRecorder()
	err.WriteCtx(rec, req)

	if rec.Code != 404 {
		t.Fatalf("got status %d, want 404", rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("got Content-Type %q, want application/json", ct)
	}

	var body map[string]any

	if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
		t.Fatalf("failed to decode body: %v", decErr)
	}

	want := map[string]any{
		"code": float64(404), "message": "not found",
		"error": "not_found", "request_id": "rid-1",
	}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("got body %v, want %v (no fields key)", body, want)
	}
}

// TestHTTPError_WriteCtx_DoesNotMutateShared проверяет сохранность общего шаблона ошибки при записи ответа.
func TestHTTPError_WriteCtx_DoesNotMutateShared(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	req = req.WithContext(WithRequestID(req.Context(), "rid-2"))

	ErrNotFound.WriteCtx(httptest.NewRecorder(), req)

	if ErrNotFound.RequestID != "" {
		t.Fatalf("shared ErrNotFound mutated: %q", ErrNotFound.RequestID)
	}
}

// TestDefaultHTTPErrors_HaveKind проверяет наличие машинного кода у шаблонов ошибок.
func TestDefaultHTTPErrors_HaveKind(t *testing.T) {
	for _, e := range []*HTTPError{
		ErrBadRequest, ErrUnauthorized, ErrForbidden, ErrNotFound,
		ErrConflict, ErrGone, ErrInternal,
	} {
		if e.Kind == "" {
			t.Errorf("code %d: empty Kind", e.Code)
		}
	}
}

// TestDefaultHTTPErrors_HaveExpectedCodes проверяет HTTP-коды шаблонов ошибок.
func TestDefaultHTTPErrors_HaveExpectedCodes(t *testing.T) {
	cases := []struct {
		// err — проверяемая HTTP-ошибка.
		err *HTTPError
		// code — ожидаемый код состояния HTTP.
		code int
	}{
		{ErrBadRequest, 400},
		{ErrUnauthorized, 401},
		{ErrForbidden, 403},
		{ErrNotFound, 404},
		{ErrConflict, 409},
		{ErrInternal, 500},
	}

	for _, c := range cases {
		if c.err.Code != c.code {
			t.Errorf("got code %d, want %d", c.err.Code, c.code)
		}

		if c.err.Message == "" {
			t.Errorf(
				"code %d: expected a non-empty explanatory message",
				c.code,
			)
		}
	}
}

// TestValidationFailed проверяет создание ошибки проверки полей.
func TestValidationFailed(t *testing.T) {
	err := ValidationFailed("invalid request", FieldError{
		Field: "name", Code: "required", Message: "name is required",
	})

	if err.Code != http.StatusUnprocessableEntity ||
		err.Kind != "validation_failed" ||
		err.Message != "invalid request" ||
		len(err.Fields) != 1 || err.Fields[0].Field != "name" {
		t.Fatalf("error = %#v", err)
	}
}
