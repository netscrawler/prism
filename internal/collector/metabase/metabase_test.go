package metabase

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"support_bot/internal/connection"

	"github.com/stretchr/testify/require"
)

type testProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (p testProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return p(ctx, kind, name)
}

type testTransport func(*http.Request) (*http.Response, error)

func (t testTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	return t(req)
}

func TestFetchReadsCurrentConnection(t *testing.T) {
	t.Parallel()

	var domains []string

	provider := testProvider(func(
		_ context.Context, kind connection.Kind, name string,
	) (connection.Entry, error) {
		require.Equal(t, connection.Metabase, kind)
		require.Equal(t, connection.DefaultName, name)

		if len(domains) == 0 {
			return connection.Entry{
				Config: connection.MetabaseConfig{
					Domain: "https://first.example",
				},
			}, nil
		}

		return connection.Entry{
			Config: connection.MetabaseConfig{Domain: "https://second.example"},
		}, nil
	})
	collector := NewWithProvider(provider)

	collector.client.Transport = testTransport(
		func(req *http.Request) (*http.Response, error) {
			domains = append(domains, req.URL.Host)
			require.Equal(
				t,
				"/api/public/card/card-id/query/json",
				req.URL.Path,
			)

			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`[{"total":5}]`)),
			}, nil
		},
	)

	for range 2 {
		rows, err := collector.Fetch(t.Context(), "card-id", nil)
		require.NoError(t, err)
		require.Equal(t, []map[string]any{{"total": float64(5)}}, rows)
	}

	require.Equal(t, []string{"first.example", "second.example"}, domains)
}
