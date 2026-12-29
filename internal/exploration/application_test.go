package exploration

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"prism/internal/collector"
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
			connection.Prometheus,
			connection.PrometheusConfig{URL: "https://metrics.example", BearerToken: "private"},
			"up",
			map[string]string{"start": "1", "end": "2", "step": "1"},
			"metrics.example/api/v1/query_range", "Bearer private", `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1,"1"]]}]}}`,
		},
		{
			connection.Grafana,
			connection.GrafanaConfig{URL: "https://alerts.example", Token: "private"},
			"history",
			map[string]string{"from": "1", "limit": "1"},
			"alerts.example/api/annotations", "Bearer private", `[{"time":1,"alertName":"ops"}]`,
		},
		{
			connection.Zabbix,
			connection.ZabbixConfig{URL: "https://monitor.example", Token: "private"},
			`{"method":"problem.get","params":{"limit":"${n}"}}`,
			map[string]string{"n": "3"},
			"monitor.example/api_jsonrpc.php", "Bearer private", `{"result":[{"name":"test"}]}`,
		},
		{
			connection.HTTP,
			connection.HTTPConfig{BaseURL: "https://service.example/base", Auth: "bearer", Token: "private"},
			"/orders",
			map[string]string{"q": "A&B"},
			"service.example/base/orders", "Bearer private", `[{"id":7}]`,
		},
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
				collector.SourceRequest{Connection: entry},
				applicationTransport(func(r *http.Request) *http.Response {
					if tc.kind == connection.Zabbix {
						require.Equal(t, http.MethodPost, r.Method)

						body, err := io.ReadAll(r.Body)
						require.NoError(t, err)
						require.Contains(t, string(body), `"limit":"3"`)
					} else {
						require.Equal(t, http.MethodGet, r.Method)
					}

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
					} else if tc.kind != connection.Zabbix {
						if tc.kind == connection.Prometheus {
							require.Equal(t, tc.object, q.Get("query"))
						}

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
				collector.SourceRequest{Connection: entry},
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

func TestApplicationRestrictions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		kind   connection.Kind
		table  string
		params map[string]string
	}{
		{connection.Prometheus, "up", map[string]string{"start": "1"}},
		{connection.Prometheus, "up", map[string]string{"start": "1", "step": "1", "end": ""}},
		{connection.Prometheus, "up", map[string]string{"time": "1", "start": "1", "end": "2", "step": "1"}},
		{connection.Prometheus, "${name}", nil},
		{connection.Grafana, "delete", nil},
		{connection.Grafana, "rules", map[string]string{"limit": "1"}},
		{connection.Grafana, "active", map[string]string{"to": "1"}},
		{connection.Grafana, "history", map[string]string{"limit": "0"}},
		{connection.Zabbix, `{"method":"host.delete.get"}`, nil},
		{connection.Zabbix, `{"method":"problem.get","params":{"limit":"${n}"}}`, nil},
		{connection.Zabbix, `{"method":"host.get","auth":"key"}`, nil},
		{connection.HTTP, "https://other.example", nil},
		{connection.HTTP, "//other.example", nil},
		{connection.HTTP, "/a/../b", nil},
		{connection.HTTP, "/a/%2e%2e/b", nil},
		{connection.HTTP, `..\orders`, nil},
		{connection.HTTP, "orders?token=x", nil},
		{connection.HTTP, "orders#data", nil},
	} {
		req := SQLRequest{
			Kind:       tc.kind,
			Connection: "shared",
			Table:      tc.table,
			Params:     tc.params,
		}
		require.False(
			t,
			req.ValidApplication(),
			"%s %s %v",
			tc.kind,
			tc.table,
			tc.params,
		)
	}
}
