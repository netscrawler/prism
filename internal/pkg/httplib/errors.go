package httplib

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// HTTPError содержит код, текст и дополнительные сведения HTTP-ошибки.
type HTTPError struct {
	// Code — код состояния HTTP-ответа.
	Code int `json:"code"`
	// Message — текст ошибки для клиента.
	Message string `json:"message"`
	// Kind — стабильный машинный код ошибки.
	Kind string `json:"error"`
	// RequestID — идентификатор запроса для сопоставления с журналом.
	RequestID string `json:"request_id"`
	// Fields — ошибки отдельных полей запроса.
	Fields []FieldError `json:"fields,omitempty"`
	// Truncated сообщает, что в ответ вошли не все ошибки полей или зависимости.
	Truncated bool `json:"truncated,omitempty"`
	// Revision — текущая версия ресурса при конфликте.
	Revision int64 `json:"revision,omitempty"`
	// ETag — метка текущей версии ресурса.
	ETag string `json:"etag,omitempty"`
	// Dependencies — объекты, препятствующие удалению ресурса.
	Dependencies []Dependency `json:"dependencies,omitempty"`
}

// Dependency содержит тип и идентификатор связанного объекта.
type Dependency struct {
	Type string    `json:"type"`
	ID   uuid.UUID `json:"id"`
}

// FieldError содержит ошибку проверки одного поля запроса.
type FieldError struct {
	// Field — имя поля с ошибкой.
	Field string `json:"field,omitempty"`
	// Path — JSON Pointer. Пустая строка указывает на корень документа.
	Path *string `json:"path,omitempty"`
	// Code — машинный код ошибки поля.
	Code string `json:"code"`
	// Message — текст ошибки поля для клиента.
	Message string `json:"message,omitempty"`
}

// NewHTTPError builds an error; kind is a stable snake_case code.
func NewHTTPError(code int, kind, message string) *HTTPError {
	return &HTTPError{Code: code, Kind: kind, Message: message}
}

// ValidationFailed returns the standard 422 error for field validation.
func ValidationFailed(message string, fields ...FieldError) *HTTPError {
	e := NewHTTPError(
		http.StatusUnprocessableEntity,
		"validation_failed",
		message,
	)

	e.Fields = fields

	return e
}

// ValidationError возвращает до 100 ошибок в порядке пути и кода.
func ValidationError(fields []FieldError) *HTTPError {
	const limit = 100

	sorted := slices.Clone(fields)
	for i := range sorted {
		field := &sorted[i]
		if field.Path == nil {
			field.Path = new(fieldPointer(field.Field))
		}

		field.Field = ""
		field.Message = cmp.Or(field.Message, "Значение не прошло проверку.")
	}

	slices.SortStableFunc(sorted, func(a, b FieldError) int {
		if order := cmp.Compare(*a.Path, *b.Path); order != 0 {
			return order
		}

		return cmp.Compare(a.Code, b.Code)
	})

	e := ValidationFailed(
		"Описание не прошло проверку.",
		sorted[:min(len(sorted), limit)]...,
	)

	e.Truncated = len(sorted) > limit

	return e
}

func fieldPointer(name string) string {
	if name == "" {
		return ""
	}

	return "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
}

// Error возвращает текст HTTP-ошибки.
func (e *HTTPError) Error() string {
	return e.Message
}

// WriteCtx sets the response status to e.Code and writes e as a JSON body with
// the request ID from r's context. It encodes a copy: Err* values are shared.
func (e *HTTPError) WriteCtx(w http.ResponseWriter, r *http.Request) {
	out := *e

	out.RequestID = RequestIDFrom(r.Context())

	w.Header().Set(ContentType, "application/json")

	if out.ETag != "" {
		w.Header().Set(HeaderETag, out.ETag)
	}

	w.WriteHeader(out.Code)

	if err := json.NewEncoder(w).Encode(&out); err != nil {
		slog.Error("write HTTP error", slog.Any("error", err))
	}
}

// requestIDKey отделяет идентификатор запроса от других значений контекста.
type requestIDKey struct{}

// WithRequestID returns ctx carrying the request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFrom returns the request ID stored in ctx, or "".
func RequestIDFrom(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey{}).(string); ok {
		return id
	}

	return ""
}

var (
	// ErrBadRequest — шаблон ошибки неверного HTTP-запроса.
	ErrBadRequest = NewHTTPError(
		http.StatusBadRequest,
		"bad_request",
		"the request could not be understood or was missing required parameters",
	)
	// ErrUnauthorized — шаблон ошибки отсутствующей или неверной аутентификации.
	ErrUnauthorized = NewHTTPError(
		http.StatusUnauthorized,
		"unauthorized",
		"authentication is required and has failed or has not been provided",
	)
	// ErrForbidden — шаблон ошибки недостаточных прав.
	ErrForbidden = NewHTTPError(
		http.StatusForbidden,
		"forbidden",
		"you do not have permission to access this resource",
	)
	// ErrNotFound — шаблон ошибки отсутствующего ресурса.
	ErrNotFound = NewHTTPError(
		http.StatusNotFound,
		"not_found",
		"the requested resource could not be found",
	)
	// ErrConflict — шаблон ошибки конфликта состояния ресурса.
	ErrConflict = NewHTTPError(
		http.StatusConflict,
		"conflict",
		"the request conflicts with the current state of the resource",
	)
	// ErrGone — шаблон ошибки истёкшей ссылки.
	ErrGone = NewHTTPError(
		http.StatusGone,
		"link_expired",
		"the link has expired",
	)
	// ErrInternal — шаблон непредвиденной ошибки сервера.
	ErrInternal = NewHTTPError(
		http.StatusInternalServerError,
		"internal",
		"an unexpected error occurred while processing the request",
	)
)
