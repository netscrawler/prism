package exploration

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"prism/internal/connection"

	"github.com/stretchr/testify/require"
)

type applicationTransport func(*http.Request) *http.Response

func (f applicationTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	return f(req), nil
}

func TestApplicationSource(t *testing.T) {
	t.Parallel()

	const card = "5b8f1b58-5c45-4ac7-abde-9ce93c75027d"

	for _, tc := range []struct {
		kind                     connection.Kind
		config                   any
		object                   string
		params                   map[string]string
		endpoint, auth, response string
	}{
		{
			connection.Jira,
			connection.JiraConfig{JiraHost: "https://issues.example", AuthToken: "private"},
			"project = ABC",
			map[string]string{"fields": "summary"},
			"issues.example/rest/api/2/search", "Bearer private", `{"issues":[{"fields":{"summary":"ready"}}]}`,
		},
		{
			connection.Metabase,
			connection.MetabaseConfig{Domain: "https://cards.example"},
			card,
			map[string]string{"team": "ops"},
			"cards.example/api/public/card/" + card + "/query/json", "", `[{"total":7}]`,
		},
		{
			connection.AppMetrica,
			connection.AppMetricaConfig{OAuthToken: "private"},
			"data",
			map[string]string{"ids": "1,2", "metrics": "users", "date1": "2026-10-01", "date2": "2026-10-02", "dimensions": "day"},
			"api.appmetrica.yandex.net/stat/v1/data", "OAuth private", `{"query":{"metrics":["users"]},"data":[{"metrics":[7]}]}`,
		},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			t.Parallel()

			req := SQLRequest{
				Kind:       tc.kind,
				Connection: "shared",
				Table:      tc.object,
				Params:     tc.params,
			}
			require.True(t, req.ValidApplication())

			entry := connection.Entry{
				Kind:   tc.kind,
				Name:   "shared",
				Config: tc.config,
			}
			data, err := req.fetchApplication(
				t.Context(),
				entry,
				applicationTransport(func(r *http.Request) *http.Response {
					require.Equal(t, http.MethodGet, r.Method)
					require.Equal(t, "https", r.URL.Scheme)
					require.Equal(t, tc.endpoint, r.URL.Host+r.URL.Path)
					require.Equal(t, tc.auth, r.Header.Get("Authorization"))

					q := r.URL.Query()
					if tc.kind == connection.Metabase {
						require.JSONEq(
							t,
							`[{"type":"category","value":"ops","target":["variable",["template-tag","team"]]}]`,
							q.Get("parameters"),
						)
					} else {
						for k, v := range tc.params {
							require.Equal(t, v, q.Get(k))
						}

						if tc.kind == connection.Jira {
							require.Equal(t, tc.object, q.Get("jql"))
						}
					}

					return &http.Response{
						StatusCode: http.StatusOK,
						Header: http.Header{
							"Content-Type": {"application/json"},
						},
						Body: io.NopCloser(
							strings.NewReader(tc.response),
						),
					}
				}),
			)
			require.NoError(t, err)
			require.Len(t, data.Rows, 1)
			require.NotEmpty(t, data.Columns)

			_, err = req.fetchApplication(
				t.Context(),
				entry,
				applicationTransport(func(r *http.Request) *http.Response {
					require.Equal(t, tc.endpoint, r.URL.Host+r.URL.Path)

					return &http.Response{
						StatusCode: http.StatusFound,
						Header: http.Header{
							"Location": {"https://elsewhere.example/"},
						},
						Body: http.NoBody,
					}
				}),
			)
			require.Error(t, err)
		})
	}
}

func TestInvalidApplication(t *testing.T) {
	t.Parallel()

	req := SQLRequest{
		Kind: connection.Metabase, Connection: "shared", Table: "../cards",
	}
	require.False(t, req.ValidApplication())

	req.Kind = connection.AppMetrica
	req.Params = map[string]string{
		"ids":     "1",
		"metrics": "users",
		"date1":   "2026-10-01",
		"date2":   "2026-10-01",
	}
	req.Table = "https://elsewhere.example/"
	require.False(t, req.ValidApplication())

	req.Table = "data"
	require.True(t, req.ValidApplication())

	for key, value := range map[string]string{"date1": "2026-10-02", "date2": "2026-09-31", "metrics": "", "ids": "1,-2"} {
		saved := req.Params[key]

		req.Params[key] = value
		require.False(t, req.ValidApplication(), key)

		req.Params[key] = saved
	}
}
