package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/api/http/handlers"

	"github.com/stretchr/testify/require"
)

func TestAuditRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	for query, want := range map[string]string{
		"unexpected=1":        "unknown_filter",
		"q=":                  "unknown_filter",
		"limit=201":           "invalid_pagination",
		"offset=-1":           "invalid_pagination",
		"actor_id=not-a-uuid": "invalid_query",
		"action=x&action=":    "invalid_query",
		"actor_id=00000000-0000-0000-0000-000000000001&actor_id=bad": "invalid_query",
		"action=x&action=%FF":                            "invalid_query",
		"object_type=x&object_type=%00":                  "invalid_query",
		"object_id=a&object_id=b":                        "invalid_query",
		"from=":                                          "invalid_query",
		"actor_ref=[]":                                   "invalid_query",
		`actor_ref=["system",null]`:                      "invalid_query",
		`object_ref=["a","b","c"]`:                       "invalid_query",
		`object_ref=["a","b"]&object_ref=["a","\u0000"]`: "invalid_query",
		`object_ref=["a","\ud800"]`:                      "invalid_query",
		"object_type=":                                   "invalid_query",
		"object_id=%ZZ":                                  "invalid_query",
		"from=yesterday":                                 "invalid_query",
		"to=2026-12-17T07:00:00":                         "invalid_query",
	} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()

			h := handlers.NewAuditHandler(nil, 0, slog.New(slog.DiscardHandler))
			req := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/audit?"+query,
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
