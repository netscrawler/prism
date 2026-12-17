package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	for query, want := range map[string]string{
		"unexpected=1":           "unknown_filter",
		"q=":                     "unknown_filter",
		"limit=201":              "invalid_pagination",
		"offset=-1":              "invalid_pagination",
		"actor_id=not-a-uuid":    "invalid_query",
		"action=x&action=y":      "invalid_query",
		"object_type=":           "invalid_query",
		"object_id=%ZZ":          "invalid_query",
		"from=yesterday":         "invalid_query",
		"to=2026-12-17T07:00:00": "invalid_query",
	} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()

			h := NewAuditHandler(nil, 0, slog.New(slog.DiscardHandler))
			req := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/lk/audit?"+query,
				http.NoBody,
			)
			rec := httptest.NewRecorder()
			h.List(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code)

			var body struct {
				Error string `json:"error"`
			}

			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, want, body.Error)
		})
	}
}
