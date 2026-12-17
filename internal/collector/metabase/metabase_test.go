package metabase

import (
	"io"
	"net/http"
	"strings"
	"testing"

	collectorpkg "support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

type testTransport func(*http.Request) (*http.Response, error)

func (t testTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	return t(req)
}

func TestFetchSourceUsesEachSnapshot(t *testing.T) {
	t.Parallel()

	var domains []string

	collector := New()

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

	for _, domain := range []string{"https://first.example", "https://second.example"} {
		got, err := collector.FetchSource(
			t.Context(),
			collectorpkg.SourceRequest{
				Connection: connection.Entry{
					Kind: connection.Metabase, Name: connection.DefaultName,
					Config: connection.MetabaseConfig{Domain: domain},
				},
				CardUUID: "card-id",
			},
		)
		require.NoError(t, err)
		require.Equal(
			t,
			[]table.Column{{Name: "total", Type: table.Integer}},
			got.Columns,
		)
		require.Equal(t, [][]any{{int64(5)}}, got.Rows)
	}

	require.Equal(t, []string{"first.example", "second.example"}, domains)
}

func TestFetchSourcePreservesJSONFields(t *testing.T) {
	m := New()

	m.client.Transport = testTransport(
		func(req *http.Request) (*http.Response, error) {
			require.Equal(t, "snapshot.example", req.URL.Host)
			require.Equal(
				t,
				"/api/public/card/card-id/query/json",
				req.URL.Path,
			)

			return &http.Response{
				StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(
					`[{"z":9007199254740993,"a":{"x":1}},{"z":2,"b":true}]`,
				)),
			}, nil
		},
	)

	got, err := m.FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Metabase,
			Name: connection.DefaultName,
			Config: connection.MetabaseConfig{
				Domain: "https://snapshot.example",
			},
		},
		CardUUID: "card-id",
	})
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{
			Name: "z",
			Type: table.Integer,
		},
		{Name: "a", Type: table.String},
		{Name: "b", Type: table.Boolean},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{
			{int64(9007199254740993), `{"x":1}`, nil},
			{int64(2), nil, true},
		},
		got.Rows,
	)
}
