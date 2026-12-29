package prometheus

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildSources проверяет настройки прямых источников и подключений через Grafana.
func TestBuildSources(t *testing.T) {
	gr := map[string]GrafanaConfig{
		"ops": {
			URL:     "https://g.example/",
			Token:   "gt",
			Timeout: 5 * time.Second,
		},
		"ops0": {URL: "https://g0.example", Token: "gt"},
	}

	bad := []struct {
		// name — название неверной настройки источника.
		name string
		// cfg — проверяемые настройки источника.
		cfg Config
		// want — ожидаемый фрагмент текста ошибки.
		want string
	}{
		{
			"оба варианта",
			Config{URL: "http://p", Grafana: "ops", DatasourceUID: "u"},
			"either url",
		},
		{"ни одного", Config{}, "neither url"},
		{
			"grafana без uid",
			Config{Grafana: "ops"},
			"both grafana and datasource_uid",
		},
		{
			"uid без grafana",
			Config{DatasourceUID: "u"},
			"both grafana and datasource_uid",
		},
		{
			"нет grafana",
			Config{Grafana: "nope", DatasourceUID: "u"},
			`grafana "nope"`,
		},
		{
			"bearer и basic",
			Config{URL: "http://p", BearerToken: "t", BasicAuth: &BasicAuth{}},
			"mutually exclusive",
		},
	}
	hasGrafana := func(name string) bool {
		_, ok := gr[name]

		return ok
	}

	for _, tc := range bad {
		err := connection.Prometheus.Validate(tc.cfg, hasGrafana)
		require.Error(t, err, tc.name)
		require.Contains(t, err.Error(), tc.want, tc.name)
	}

	cfgs := map[string]Config{
		"plain":  {URL: "http://p/"},
		"bearer": {URL: "http://p", BearerToken: "bt", Timeout: time.Second},
		"basic": {
			URL:       "http://p",
			BasicAuth: &BasicAuth{User: "u", Password: "pw"},
		},
		"proxy":  {Grafana: "ops", DatasourceUID: "abc"},
		"proxy2": {Grafana: "ops", DatasourceUID: "abc", Timeout: time.Minute},
		"proxy0": {Grafana: "ops0", DatasourceUID: "abc"},
	}
	srcs := make(map[string]source, len(cfgs))

	for name, cfg := range cfgs {
		require.NoError(t, connection.Prometheus.Validate(cfg, hasGrafana))

		srcs[name] = buildSource(cfg, gr[cfg.Grafana])
	}

	req := func(name string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		if a := srcs[name].auth; a != nil {
			a(r)
		}

		return r
	}

	require.Equal(t, "http://p", srcs["plain"].baseURL)
	require.Empty(t, req("plain").Header.Get(httplib.Authorization))
	require.Equal(t, defaultTimeout, srcs["plain"].timeout)
	require.Equal(
		t,
		"Bearer bt",
		req("bearer").Header.Get(httplib.Authorization),
	)
	require.Equal(t, time.Second, srcs["bearer"].timeout)

	u, p, ok := req("basic").BasicAuth()
	require.True(t, ok)
	require.Equal(t, "u", u)
	require.Equal(t, "pw", p)

	require.Equal(
		t,
		"https://g.example/api/datasources/proxy/uid/abc",
		srcs["proxy"].baseURL,
	)
	require.Equal(
		t,
		"Bearer gt",
		req("proxy").Header.Get(httplib.Authorization),
	)
	require.Equal(t, 5*time.Second, srcs["proxy"].timeout)
	require.Equal(t, time.Minute, srcs["proxy2"].timeout)
	require.Equal(t, defaultTimeout, srcs["proxy0"].timeout)
}

func TestFetchSourceReloadsGrafanaProxy(t *testing.T) {
	const (
		firstToken  = "proxy-first-token"
		secondToken = "proxy-second-token"
	)

	auths := make(chan string, 2)
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(
				t,
				"/api/datasources/proxy/uid/abc/api/v1/query",
				r.URL.Path,
			)

			auth := r.Header.Get(httplib.Authorization)
			auths <- auth

			body := `{"status":"success","warnings":["receiver showed ` + auth + `"],` +
				`"data":{"resultType":"vector","result":[]}}`

			_, _ = io.WriteString(w, body)
		}),
	)

	defer srv.Close()

	var log bytes.Buffer

	c := New(slog.New(slog.NewTextHandler(&log, nil)))
	req := collector.SourceRequest{
		Query: "up",
		Connection: connection.Entry{
			Kind: connection.Prometheus, Name: "main",
			Config: Config{Grafana: "ops", DatasourceUID: "abc"},
		},
		Grafana: connection.Entry{Kind: connection.Grafana, Name: "ops"},
	}

	for _, current := range []string{firstToken, secondToken} {
		req.Grafana.Config = GrafanaConfig{
			URL:   srv.URL,
			Token: secret.String(current),
		}

		_, err := c.FetchSource(t.Context(), req)
		require.NoError(t, err)
		require.Equal(t, "Bearer "+current, <-auths)
	}

	require.Equal(t, 2, strings.Count(log.String(), "count=1"))
	require.NotContains(t, log.String(), "receiver showed")
	require.NotContains(t, log.String(), firstToken)
	require.NotContains(t, log.String(), secondToken)
}

func TestFetchSourceRedactsBasicAuthBeforeLoggingAndTruncation(t *testing.T) {
	const credential = "dTp6IQ==" // Строка Basic для тестовых учётных данных.

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(
				t,
				"Basic "+credential,
				r.Header.Get(httplib.Authorization),
			)

			if r.URL.Query().Get("query") == "warn" {
				respond(
					`{"status":"success","warnings":["saw dTp6IQ== and z!"],"data":{"resultType":"vector","result":[]}}`,
				)(
					w,
					r,
				)

				return
			}

			w.WriteHeader(http.StatusUnauthorized)

			const prefix = `{"message":"`

			body := prefix + strings.Repeat(
				".",
				198-len(prefix),
			) + credential + `"}`

			_, _ = io.WriteString(w, body)
		}),
	)
	defer srv.Close()

	var log bytes.Buffer

	c := New(slog.New(slog.NewTextHandler(&log, nil)))
	req := collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Prometheus, Name: "main",
			Config: Config{
				URL: srv.URL, BasicAuth: &BasicAuth{User: "u", Password: "z!"},
			},
		},
		Query: "warn",
	}
	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Contains(t, log.String(), "count=1")
	require.NotContains(t, log.String(), credential)
	require.NotContains(t, log.String(), "z!")
	require.NotContains(t, log.String(), "saw")

	req.Query = "fail"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "HTTP 401")
	require.NotContains(t, err.Error(), credential[:2])
}

// TestBuildRequest проверяет выбор мгновенного запроса или запроса интервала и подстановку параметров.
func TestBuildRequest(t *testing.T) {
	path, v, err := buildRequest(`sum(rate(x{s="${svc}"}[${rng}])) $raw`,
		map[string]string{"svc": "api", "rng": "5m", "extra": "1"})
	require.NoError(t, err)
	require.Equal(t, "/api/v1/query", path)
	require.Equal(t, url.Values{"query": {`sum(rate(x{s="api"}[5m])) $raw`}}, v)

	_, _, err = buildRequest("up{e=${env}}", map[string]string{})
	require.ErrorContains(t, err, "env")

	_, v, err = buildRequest("up", map[string]string{"time": "123"})
	require.NoError(t, err)
	require.Equal(t, url.Values{"query": {"up"}, "time": {"123"}}, v)

	path, v, err = buildRequest(
		"up",
		map[string]string{
			"start": "1",
			"end":   "2",
			"step":  "1h",
			"time":  "9",
			"x":     "y",
		},
	)
	require.NoError(t, err)
	require.Equal(t, "/api/v1/query_range", path)
	require.Equal(
		t,
		url.Values{
			"query": {"up"},
			"start": {"1"},
			"end":   {"2"},
			"step":  {"1h"},
		},
		v,
	)

	_, _, err = buildRequest("up", map[string]string{"start": "1"})
	require.ErrorContains(t, err, "end, step")
}

// newTestSource создаёт снимок прямого подключения к тестовому серверу Prometheus.
func newTestSource(t *testing.T, h http.HandlerFunc) collector.SourceRequest {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Prometheus, Name: "main",
			Config: Config{URL: srv.URL},
		},
		Query: "up",
	}
}

// respond отправляет тестовый ответ Prometheus API.
func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httplib.ContentType, "application/json")

		_, _ = io.WriteString(w, body)
	}
}

// TestFetchSourceVector проверяет преобразование мгновенного вектора в строки отчёта.
func TestFetchSourceVector(t *testing.T) {
	var got *http.Request

	c := New(slog.New(slog.DiscardHandler))
	req := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		respond(
			`{"status":"success","warnings":["w"],"data":{"resultType":"vector","result":[
			{"metric":{"__name__":"up","job":"api"},"value":[1700000000,"1"]},
			{"metric":{"job":"nan"},"value":[1700000000,"NaN"]},
			{"metric":{"job":"hist"},"histogram":[1700000000,{}]}]}}`,
		)(
			w,
			r,
		)
	})

	req.Params = map[string]string{"time": "42"}

	data, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "/api/v1/query", got.URL.Path)
	require.Equal(t, "up", got.URL.Query().Get("query"))
	require.Equal(t, "42", got.URL.Query().Get("time"))
	require.Equal(t, []table.Column{
		{Name: "metric", Type: table.String},
		{Name: "job", Type: table.String},
		{Name: "value", Type: table.Number},
	}, data.Columns)
	require.Equal(t, [][]any{
		{"up", "api", float64(1)},
		{nil, "nan", nil},
		{nil, "hist", nil},
	}, data.Rows)
}

// TestFetchSourceMatrix проверяет преобразование матрицы временных рядов в строки отчёта.
func TestFetchSourceMatrix(t *testing.T) {
	var got *http.Request

	c := New(slog.New(slog.DiscardHandler))
	req := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		respond(`{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"__name__":"up"},"values":[[1700000000,"1"],[1700003600.5,"+Inf"]]}]}}`)(w, r)
	})

	req.Params = map[string]string{"start": "1", "end": "2", "step": "1h"}

	data, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "/api/v1/query_range", got.URL.Path)
	require.Equal(t, "1h", got.URL.Query().Get("step"))
	require.Equal(t, []table.Column{
		{Name: "metric", Type: table.String},
		{Name: "timestamp", Type: table.DateTime},
		{Name: "value", Type: table.Number},
	}, data.Columns)
	require.Equal(t, [][]any{
		{"up", time.Unix(1700000000, 0).UTC(), float64(1)},
		{"up", time.Unix(1700003600, 500000000).UTC(), nil},
	}, data.Rows)
}

// TestFetchSourceErrors проверяет обработку ошибок HTTP и Prometheus API.
func TestFetchSourceErrors(t *testing.T) {
	c := New(slog.New(slog.DiscardHandler))
	req := newTestSource(
		t,
		respond(
			`{"status":"error","errorType":"bad_data","error":"parse error"}`,
		),
	)

	req.Query = "up{"

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "bad_data: parse error")

	_, err = c.FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{Kind: connection.Prometheus, Name: "nope"},
		Query:      "up",
	})
	require.EqualError(t, err, `prometheus connection "nope" is unavailable`)

	req = newTestSource(
		t,
		respond(
			`{"status":"success","data":{"resultType":"scalar","result":[1,"2"]}}`,
		),
	)
	req.Query = "1+1"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "scalar")

	req = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)

		_, _ = io.WriteString(w, "<html>bad gateway</html>")
	})
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "502")

	req = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)

		_, _ = io.WriteString(w, `{"message":"invalid API key"}`)
	})
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "HTTP 401")
	require.ErrorContains(t, err, "invalid API key")

	req = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(
			w,
			`{"status":"success","data":{"resultType":"vector","result":null}}`,
		)
	})
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "result array")

	req = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)

		_, _ = io.WriteString(
			w,
			`{"status":"success","data":{"resultType":"vector","result":[]}}`,
		)
	})
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "HTTP 403")
}

// TestFetchSourceAuth проверяет передачу настроек авторизации в HTTP-запросе.
func TestFetchSourceAuth(t *testing.T) {
	var got *http.Request

	h := func(w http.ResponseWriter, r *http.Request) {
		got = r
		respond(
			`{"status":"success","data":{"resultType":"vector","result":[]}}`,
		)(
			w,
			r,
		)
	}

	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	c := New(slog.New(slog.DiscardHandler))
	req := collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Prometheus, Name: "main",
			Config: Config{Grafana: "ops", DatasourceUID: "abc"},
		},
		Query: "up",
	}
	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "grafana \"ops\" is unavailable")

	req.Grafana = connection.Entry{
		Kind: connection.Grafana, Name: "ops",
		Config: GrafanaConfig{URL: srv.URL, Token: "gt"},
	}
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		"/api/datasources/proxy/uid/abc/api/v1/query",
		got.URL.Path,
	)
	require.Equal(t, "Bearer gt", got.Header.Get(httplib.Authorization))

	req.Connection.Config = Config{
		URL:       srv.URL,
		BasicAuth: &BasicAuth{User: "u", Password: "p"},
	}
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	u, p, ok := got.BasicAuth()
	require.True(t, ok)
	require.Equal(t, "u", u)
	require.Equal(t, "p", p)
}

func TestFetchSourceSnapshotProxy(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(
				t,
				"/api/datasources/proxy/uid/snapshot/api/v1/query",
				r.URL.Path,
			)
			assert.Equal(
				t,
				"Bearer snapshot-token",
				r.Header.Get(httplib.Authorization),
			)
			assert.Equal(t, "up", r.URL.Query().Get("query"))

			_, _ = io.WriteString(
				w,
				`{"status":"success","warnings":["sensitive filter"],"data":{"resultType":"vector","result":[
			{"metric":{"z":"first","a":"second"},"value":[0,"NaN"]},
			{"metric":{"b":"third","z":"fourth"},"value":[0,"1"]}]}}`,
			)
		}),
	)
	defer server.Close()

	var log bytes.Buffer

	c := New(slog.New(slog.NewTextHandler(&log, nil)))
	got, err := c.FetchSource(t.Context(), collector.SourceRequest{
		Query: "up",
		Connection: connection.Entry{
			Kind: connection.Prometheus, Name: "main",
			Config: Config{Grafana: "dash", DatasourceUID: "snapshot"},
		},
		Grafana: connection.Entry{
			Kind: connection.Grafana, Name: "dash",
			Config: GrafanaConfig{URL: server.URL, Token: "snapshot-token"},
		},
	})
	require.NoError(t, err)
	require.Contains(t, log.String(), "count=1")
	require.NotContains(t, log.String(), "sensitive filter")
	require.Equal(t, []table.Column{
		{Name: "z", Type: table.String},
		{Name: "a", Type: table.String},
		{Name: "b", Type: table.String},
		{Name: "value", Type: table.Number},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{
			{"first", "second", nil, nil},
			{"fourth", nil, "third", float64(1)},
		},
		got.Rows,
	)
}
