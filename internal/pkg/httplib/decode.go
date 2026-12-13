// Package httplib содержит HTTP-ответы, маршрутизацию и разбор запросов.
package httplib

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

// Decode strictly reads and JSON-decodes the request body into T, capped at
// maxBytes. json/v2 already rejects invalid UTF-8, trailing data and duplicate
// keys at any depth, and matches member names case-sensitively.
func Decode[T any](r *http.Request, maxBytes int64) (T, *HTTPError) {
	var v T

	buf, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return v, invalidJSON("failed to read request body: " + err.Error())
	}

	if int64(len(buf)) > maxBytes {
		return v, NewHTTPError(
			http.StatusRequestEntityTooLarge,
			"body_too_large",
			"request body exceeds maximum allowed size",
		)
	}

	if len(bytes.TrimSpace(buf)) == 0 {
		return v, invalidJSON("request body is required")
	}

	if !isJSONContentType(r.Header.Get("Content-Type")) {
		return v, NewHTTPError(
			http.StatusUnsupportedMediaType,
			"unsupported_media_type",
			"Content-Type must be application/json (charset utf-8)",
		)
	}

	err = json.Unmarshal(buf, &v, json.RejectUnknownMembers(true))
	if errors.Is(err, json.ErrUnknownName) {
		return v, NewHTTPError(
			http.StatusBadRequest,
			"unknown_field",
			"invalid request body: "+err.Error(),
		)
	}

	if err != nil {
		return v, invalidJSON("invalid request body: " + err.Error())
	}

	return v, nil
}

// invalidJSON возвращает ошибку для недопустимого JSON-тела запроса.
func invalidJSON(msg string) *HTTPError {
	return NewHTTPError(http.StatusBadRequest, "invalid_json", msg)
}

// isJSONContentType проверяет тип содержимого JSON с необязательными параметрами.
func isJSONContentType(ct string) bool {
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt != "application/json" {
		return false
	}

	cs, ok := params["charset"]

	return !ok || strings.EqualFold(cs, "utf-8")
}
