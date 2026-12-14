package jira

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	collectorpkg "support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/secret"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFetchSendsRealToken проверяет передачу настоящего токена в запросе Jira.
func TestFetchSendsRealToken(t *testing.T) {
	var got string

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{}`))
		}),
	)
	defer srv.Close()

	_, err := New(
		Config{AuthToken: "jira-secret", JiraHost: srv.URL},
	).Fetch(t.Context(), "x", nil)
	require.NoError(t, err)
	require.Equal(t, "Bearer jira-secret", got)
}

type testProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (p testProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return p(ctx, kind, name)
}

func TestFetchReadsCurrentConnection(t *testing.T) {
	t.Parallel()

	auth := make(chan string, 2)
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth <- r.Header.Get("Authorization")

			assert.Equal(t, "project = support", r.URL.Query().Get("jql"))

			_, _ = w.Write([]byte(`{}`))
		}),
	)
	t.Cleanup(srv.Close)

	cfg := Config{JiraHost: srv.URL}
	collector := NewWithProvider(testProvider(func(
		_ context.Context, kind connection.Kind, name string,
	) (connection.Entry, error) {
		require.Equal(t, connection.Jira, kind)
		require.Equal(t, connection.DefaultName, name)

		return connection.Entry{Config: cfg}, nil
	}))

	for _, token := range []secret.String{"initial-token", "updated-token"} {
		cfg.AuthToken = token

		_, err := collector.Fetch(t.Context(), "project = support", nil)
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
				r.Header.Get("Authorization"),
			)

			_, _ = w.Write([]byte(`{"total":2,"issues":[
			{"key":"QA-1","fields":{"z":1,"a":{"b":true}},"id":"1"},
			{"key":"QA-2","fields":{"c":"done"}}]}`))
		}),
	)
	defer srv.Close()

	got, err := NewWithProvider(
		nil,
	).FetchSource(t.Context(), collectorpkg.SourceRequest{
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
