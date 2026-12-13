// Package httplib_test проверяет разбор страниц HTTP-ответов через публичный API.
package httplib_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"support_bot/internal/pkg/httplib"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParsePage проверяет пределы страниц, поиск и разрешённые фильтры.
func TestParsePage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// query — параметры строки запроса.
		query string
		// allowed — разрешённые имена фильтров.
		allowed []string
		// want — ожидаемые параметры страницы.
		want httplib.Page
		// kind — ожидаемый машинный код ошибки.
		kind string
	}{
		{name: "defaults", query: "", want: httplib.Page{Limit: 50}},
		{name: "limit min", query: "limit=1", want: httplib.Page{Limit: 1}},
		{name: "limit max", query: "limit=200", want: httplib.Page{Limit: 200}},
		{
			name:  "offset",
			query: "offset=7",
			want:  httplib.Page{Limit: 50, Offset: 7},
		},
		{name: "limit zero", query: "limit=0", kind: "invalid_pagination"},
		{name: "limit over", query: "limit=201", kind: "invalid_pagination"},
		{name: "limit nan", query: "limit=abc", kind: "invalid_pagination"},
		{name: "limit empty", query: "limit=", kind: "invalid_pagination"},
		{
			name:  "limit repeated",
			query: "limit=1&limit=2",
			kind:  "invalid_pagination",
		},
		{
			name:  "offset negative",
			query: "offset=-1",
			kind:  "invalid_pagination",
		},
		{name: "offset nan", query: "offset=abc", kind: "invalid_pagination"},
		{
			name:  "offset repeated",
			query: "offset=1&offset=2",
			kind:  "invalid_pagination",
		},
		{
			name:  "q 200 runes",
			query: "q=" + strings.Repeat("я", 200),
			want:  httplib.Page{Limit: 50, Q: strings.Repeat("я", 200)},
		},
		{
			name:  "q 201 runes",
			query: "q=" + strings.Repeat("я", 201),
			kind:  "invalid_query",
		},
		{name: "q repeated", query: "q=a&q=b", kind: "invalid_query"},
		{name: "unknown filter", query: "x=1", kind: "unknown_filter"},
		{
			name:    "allowed filter",
			query:   "status=x",
			allowed: []string{"status"},
			want:    httplib.Page{Limit: 50},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequest(http.MethodGet, "/?"+tt.query, http.NoBody)

			got, herr := httplib.ParsePage(r, tt.allowed...)
			if tt.kind != "" {
				require.NotNil(t, herr)
				assert.Equal(t, http.StatusBadRequest, herr.Code)
				assert.Equal(t, tt.kind, herr.Kind)

				return
			}

			require.Nil(t, herr)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestParsePage_UnknownFilterMessage проверяет текст ошибки для неизвестного фильтра.
func TestParsePage_UnknownFilterMessage(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequest(http.MethodGet, "/?x=1", http.NoBody)

	_, herr := httplib.ParsePage(r)
	require.NotNil(t, herr)
	assert.Equal(t, `unknown query parameter "x"`, herr.Message)
}

// TestNewList_NilItemsMarshalEmpty проверяет пустой JSON-массив для nil-списка.
func TestNewList_NilItemsMarshalEmpty(t *testing.T) {
	t.Parallel()

	b, err := json.Marshal(httplib.NewList[int](nil, 0))
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0}`, string(b))
}
