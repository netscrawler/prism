package connection

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

func TestConnectionCheckHTTPRequest(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			if r.URL.Path != "/prefix" ||
				r.Header.Get(httplib.XTestToken) != "fixture-token" {
				w.WriteHeader(http.StatusUnauthorized)

				return
			}

			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)

				return
			}

			w.WriteHeader(http.StatusOK)
		}),
	)
	t.Cleanup(srv.Close)

	cfg := HTTPConfig{
		BaseURL:    srv.URL + "/prefix",
		Auth:       "header",
		AuthHeader: httplib.XTestToken,
		Token:      "fixture-token",
	}
	require.NoError(t, HTTP.Test(t.Context(), cfg, nil))
	require.Equal(t, int32(2), calls.Load())

	cfg.Token = "invalid-fixture-token"

	require.ErrorIs(t, HTTP.Test(t.Context(), cfg, nil), ErrCheckAuthFailed)
}

func TestConnectionCheckRejectsRedirect(t *testing.T) {
	t.Parallel()

	var reached atomic.Bool

	destination := httptest.NewServer(
		http.HandlerFunc(
			func(http.ResponseWriter, *http.Request) { reached.Store(true) },
		),
	)
	t.Cleanup(destination.Close)

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
		}),
	)
	t.Cleanup(srv.Close)

	err := HTTP.Test(t.Context(), HTTPConfig{BaseURL: srv.URL}, nil)
	require.ErrorIs(t, err, ErrCheckRedirectRejected)
	require.False(t, reached.Load())
}

func TestConnectionCheckValidatesTLS(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	)
	t.Cleanup(srv.Close)

	require.ErrorIs(
		t,
		HTTP.Test(t.Context(), HTTPConfig{BaseURL: srv.URL}, nil),
		ErrCheckTLSFailed,
	)
}

type checkRoundTripper func(*http.Request) (*http.Response, error)

func (fn checkRoundTripper) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	return fn(req)
}

func TestConnectionCheckDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		client := &http.Client{
			Transport: checkRoundTripper(
				func(req *http.Request) (*http.Response, error) {
					<-req.Context().Done()

					return nil, req.Context().Err()
				},
			),
		}
		start := time.Now()
		err := HTTP.test(
			t.Context(),
			HTTPConfig{BaseURL: "http://example.test"},
			nil,
			client,
		)

		require.ErrorIs(t, err, ErrCheckTimeout)
		require.Equal(t, 10*time.Second, time.Since(start))
	})
}

func TestConnectionCheckZabbixEnvelope(t *testing.T) {
	t.Parallel()

	var valid atomic.Bool

	valid.Store(true)

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string            `json:"method"`
				Params map[string]string `json:"params"`
			}

			if r.URL.Path != "/api_jsonrpc.php" ||
				json.NewDecoder(r.Body).Decode(&req) != nil {
				w.WriteHeader(http.StatusBadRequest)

				return
			}

			switch req.Method {
			case "apiinfo.version":
				_, _ = w.Write(
					[]byte(`{"jsonrpc":"2.0","id":1,"result":"7.4.0"}`),
				)

			case "user.checkAuthentication":
				if valid.Load() && req.Params["token"] == "fixture-token" {
					_, _ = w.Write(
						[]byte(
							`{"jsonrpc":"2.0","id":1,"result":{"userid":"1"}}`,
						),
					)
				} else {
					_, _ = w.Write(
						[]byte(
							`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"data":"fixture-sensitive-response"}}`,
						),
					)
				}

			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		}),
	)
	t.Cleanup(srv.Close)

	cfg := ZabbixConfig{URL: srv.URL, Token: "fixture-token"}
	require.NoError(t, Zabbix.Test(t.Context(), cfg, nil))

	valid.Store(false)

	err := Zabbix.Test(t.Context(), cfg, nil)
	require.ErrorIs(t, err, ErrCheckAuthFailed)
	require.NotContains(t, err.Error(), "fixture-sensitive-response")
}

func TestConnectionCheckKindPaths(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			expected := map[string]string{
				"/grafana/api/health": "Bearer fixture-grafana",
				"/grafana/api/user":   "Bearer fixture-grafana",
				"/grafana/api/datasources/proxy/uid/ds/api/v1/status/buildinfo": "Bearer fixture-grafana",
				"/prom/api/v1/status/buildinfo":                                 "Bearer fixture-prom",
				"/jira/rest/api/2/myself":                                       "Bearer fixture-jira",
				"/metabase/api/health":                                          "",
			}
			auth, known := expected[r.URL.Path]

			if !known || r.Method != http.MethodGet ||
				r.Header.Get(httplib.Authorization) != auth {
				w.WriteHeader(http.StatusBadRequest)
			}
		}),
	)
	t.Cleanup(srv.Close)

	grafana := GrafanaConfig{
		URL:   srv.URL + "/grafana",
		Token: "fixture-grafana",
	}
	provider := NewStaticProvider(
		[]Entry{{Name: "dash", Kind: Grafana, Config: grafana}},
	)

	for _, tc := range []struct {
		kind Kind
		cfg  any
	}{
		{Grafana, grafana},
		{Prometheus, PrometheusConfig{URL: srv.URL + "/prom", BearerToken: "fixture-prom"}},
		{Prometheus, PrometheusConfig{Grafana: "dash", DatasourceUID: "ds"}},
		{Jira, JiraConfig{JiraHost: srv.URL + "/jira", AuthToken: "fixture-jira"}},
		{Metabase, MetabaseConfig{Domain: srv.URL + "/metabase"}},
	} {
		require.NoError(
			t,
			tc.kind.Test(t.Context(), tc.cfg, provider),
			"%s",
			tc.kind,
		)
	}
}

func TestConnectionCheckAppMetricaAuth(t *testing.T) {
	t.Parallel()

	var request *http.Request

	client := &http.Client{
		Transport: checkRoundTripper(
			func(req *http.Request) (*http.Response, error) {
				request = req

				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       http.NoBody,
				}, nil
			},
		),
	}
	require.NoError(
		t,
		AppMetrica.test(
			t.Context(),
			AppMetricaConfig{OAuthToken: "fixture-oauth"},
			nil,
			client,
		),
	)
	require.Equal(
		t,
		&url.URL{
			Scheme: "https",
			Host:   "api.appmetrica.yandex.ru",
			Path:   "/management/v1/applications",
		},
		request.URL,
	)
	require.Equal(
		t,
		"OAuth fixture-oauth",
		request.Header.Get(httplib.Authorization),
	)
}

func TestHTTPProbeAuthorization(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		cfg          HTTPConfig
		auth, header string
	}{
		{HTTPConfig{}, "", ""},
		{HTTPConfig{Auth: "bearer", Token: "fixture"}, "Bearer fixture", ""},
		{HTTPConfig{Auth: "basic", User: "u", Password: "p"}, "Basic dTpw", ""},
		{HTTPConfig{Auth: "header", AuthHeader: httplib.XTestToken, Token: "fixture"}, "", "fixture"},
	} {
		srv := httptest.NewServer(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodHead ||
					r.Header.Get(httplib.Authorization) != tc.auth ||
					r.Header.Get(httplib.XTestToken) != tc.header {
					t.Errorf("unexpected probe for auth %q", tc.cfg.Auth)
				}

				w.WriteHeader(http.StatusNoContent)
			}),
		)
		t.Cleanup(srv.Close)

		tc.cfg.BaseURL = srv.URL
		require.NoError(t, HTTP.Test(t.Context(), tc.cfg, nil))
	}
}
