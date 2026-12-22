package jira

import (
	"net/http"
	"net/http/httptest"
	"testing"

	collectorpkg "prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFetchSourceSendsRealToken проверяет передачу настоящего токена в запросе Jira.
func TestFetchSourceSendsRealToken(t *testing.T) {
	var got string

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get(httplib.Authorization)
			_, _ = w.Write([]byte(`{}`))
		}),
	)
	defer srv.Close()

	_, err := New().FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Jira, Name: connection.DefaultName,
			Config: Config{AuthToken: "jira-secret", JiraHost: srv.URL},
		},
		CardUUID: "x",
	})
	require.NoError(t, err)
	require.Equal(t, "Bearer jira-secret", got)
}

func TestFetchSourceUsesEachSnapshot(t *testing.T) {
	t.Parallel()

	auth := make(chan string, 2)
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth <- r.Header.Get(httplib.Authorization)

			assert.Equal(t, "project = support", r.URL.Query().Get("jql"))

			_, _ = w.Write([]byte(`{}`))
		}),
	)
	t.Cleanup(srv.Close)

	collector := New()
	for _, token := range []secret.String{"initial-token", "updated-token"} {
		_, err := collector.FetchSource(t.Context(), collectorpkg.SourceRequest{
			Connection: connection.Entry{
				Kind: connection.Jira, Name: connection.DefaultName,
				Config: Config{JiraHost: srv.URL, AuthToken: token},
			},
			CardUUID: "project = support",
		})
		require.NoError(t, err)
		require.Equal(t, "Bearer "+token.Value(), <-auth)
	}
}

func TestFetchSourceTablesIssuesInResponseOrder(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/jira/rest/api/2/search", r.URL.Path)
			assert.Equal(t, "project = QA", r.URL.Query().Get("jql"))
			assert.Equal(t, "20", r.URL.Query().Get("maxResults"))
			assert.Equal(
				t,
				"Bearer snapshot-token",
				r.Header.Get(httplib.Authorization),
			)

			_, _ = w.Write([]byte(`{"total":2,"issues":[
			{"key":"QA-1","fields":{"z":1,"a":{"b":true}},"id":"1"},
			{"key":"QA-2","fields":{"c":"done"}}]}`))
		}),
	)
	defer srv.Close()

	got, err := New().FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Jira,
			Name: connection.DefaultName,
			Config: Config{
				JiraHost:  srv.URL + "/jira",
				AuthToken: "snapshot-token",
			},
		},
		CardUUID: "project = QA",
		Params:   map[string]string{"maxResults": "20"},
	})
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "key", Type: table.String},
		{Name: "z", Type: table.Integer},
		{Name: "a.b", Type: table.Boolean},
		{Name: "id", Type: table.String},
		{Name: "c", Type: table.String},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{
			{"QA-1", int64(1), true, "1", nil},
			{"QA-2", nil, nil, nil, "done"},
		},
		got.Rows,
	)
}
