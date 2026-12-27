package httpcoll

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	collectorpkg "prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSecret хранит тестовое значение секрета и разрешённый хост.
type fakeSecret struct {
	// value — тестовое значение секрета.
	value string
	// host — хост, на который разрешено отправить секрет.
	host string
}

// fakeSecrets имитирует хранилище секретов по имени.
type fakeSecrets map[string]fakeSecret

// local — секрет, привязанный к хосту тестового сервера без порта.
func local(v string) fakeSecret { return fakeSecret{v, "127.0.0.1"} }

// Get возвращает тестовый секрет или ошибку отсутствия имени.
func (f fakeSecrets) Get(
	_ context.Context,
	name string,
) (string, string, error) {
	v, ok := f[name]
	if !ok {
		return "", "", errors.New("secret not found")
	}

	return v.value, v.host, nil
}

// newServer поднимает сервер и считает запросы.
func newServer(
	t *testing.T,
	h http.HandlerFunc,
) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			h(w, r)
		}),
	)
	t.Cleanup(srv.Close)

	return srv, &calls
}

// jsonReply создаёт обработчик с заданным JSON-ответом.
func jsonReply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httplib.ContentType, "application/json")

		_, _ = w.Write([]byte(body))
	}
}

// TestAbsoluteURL проверяет запрос к абсолютному URL без настройки источника.
func sourceEntry(cfg Config) connection.Entry {
	return connection.Entry{Kind: connection.HTTP, Name: "s", Config: cfg}
}

func TestAbsoluteURL(t *testing.T) {
	t.Parallel()

	var path string

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		jsonReply(`{"a":1}`)(w, r)
	})
	c := New(nil)

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{CardUUID: srv.URL + "/v1/stats"},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1/stats", path)
}

// TestHeadersOverride проверяет приоритет заголовков узла над заголовками источника.
func TestHeadersOverride(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/data?limit=1", r.URL.RequestURI())
		assert.Equal(
			t,
			[]string{"application/json"},
			r.Header.Values(httplib.Accept),
		)
		assert.Equal(t, "1", r.Header.Get(httplib.XExtra))
		assert.Equal(t, []string{""}, r.Header.Values("X-Empty"))
		jsonReply(`[]`)(w, r)
	})
	cfg := Config{
		BaseURL: srv.URL,
		Headers: map[string]string{
			httplib.Accept: "text/csv",
			httplib.XExtra: "1",
			"X-Empty":      "original",
		},
	}
	c := New(nil)

	_, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: sourceEntry(cfg),
		Query:      "data",
		Params:     map[string]string{"limit": "1"},
		Options: []byte(
			`{"headers":{"accept":"application/json","x-empty":""}}`,
		),
	})
	require.NoError(t, err)
}

func TestDuplicateHeadersRejectedBeforeRequest(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))
	cfg := Config{
		BaseURL: srv.URL,
		Headers: map[string]string{"X-Review": "private", "x-review": "other"},
	}
	require.Error(t, connection.HTTP.Validate(cfg, nil))
	require.Error(t, connection.HTTP.Test(t.Context(), cfg, nil))

	for _, req := range []collectorpkg.SourceRequest{
		{Connection: sourceEntry(cfg)},
		{CardUUID: srv.URL, Options: []byte(`{"headers":{"X-Review":"private","x-review":"other"}}`)},
	} {
		_, err := New(nil).FetchSource(t.Context(), req)
		require.ErrorContains(t, err, "duplicate")
		require.NotContains(t, err.Error(), "private")
	}

	require.Zero(t, calls.Load())
}

func TestHTTPTimeoutPriority(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw              string
		configured, want time.Duration
	}{
		{`{"timeout":"1m30s"}`, 10 * time.Second, 90 * time.Second},
		{`{"timeout":"1500ms"}`, 10 * time.Second, 1500 * time.Millisecond},
		{`{"timeout":""}`, 10 * time.Second, 10 * time.Second},
		{`{}`, 0, 30 * time.Second},
	} {
		opts, _, err := parseOptions([]byte(tc.raw))
		require.NoError(t, err)
		require.Equal(t, tc.want, opts.requestTimeout(tc.configured))
	}
}

// TestBadOptions проверяет отклонение неверных настроек HTTP-узла.
func TestBadOptions(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))
	c := New(nil)

	for opts, want := range map[string]string{
		`{"fromat":"csv"}`:   "fromat",
		`{"format":"html"}`:  "html",
		`{"auth":"digest"}`:  "digest",
		`{"delimiter":";;"}`: "delimiter",
		`{"timeout":"soon"}`: "soon",
	} {
		_, err := c.FetchSource(
			t.Context(),
			collectorpkg.SourceRequest{
				CardUUID: srv.URL,
				Options:  []byte(opts),
			},
		)
		require.ErrorContains(t, err, want)
	}

	assert.Zero(t, calls.Load())

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{CardUUID: srv.URL, Options: []byte(`{}`)},
	)
	require.NoError(t, err)
}

// TestAuthFromConfig проверяет заголовки авторизации из настроек источника.
func TestAuthFromConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name — название сценария авторизации из настроек.
		name string
		// cfg — настройки HTTP-источника.
		cfg Config
		// check проверяет заголовки отправленного запроса.
		check func(t *testing.T, r *http.Request)
	}{
		{
			"none",
			Config{},
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Empty(t, r.Header.Get(httplib.Authorization))
				assert.Empty(t, r.Header.Get(httplib.XAPIKey))
			},
		},
		{
			"bearer",
			Config{Auth: "bearer", Token: "t0ken"},
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Equal(
					t,
					"Bearer t0ken",
					r.Header.Get(httplib.Authorization),
				)
			},
		},
		{
			"basic",
			Config{Auth: "basic", User: "u", Password: "pass"},
			func(t *testing.T, r *http.Request) {
				t.Helper()

				u, p, ok := r.BasicAuth()
				assert.True(t, ok)
				assert.Equal(t, "u", u)
				assert.Equal(t, "pass", p)
			},
		},
		{
			"header",
			Config{Auth: "header", AuthHeader: httplib.XAPIKey, Token: "k3y!"},
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Equal(t, "k3y!", r.Header.Get(httplib.XAPIKey))
				assert.Empty(t, r.Header.Get(httplib.Authorization))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got *http.Request

			srv, _ := newServer(
				t,
				func(w http.ResponseWriter, r *http.Request) {
					got = r
					jsonReply(`[]`)(w, r)
				},
			)

			tt.cfg.BaseURL = srv.URL

			_, err := New(
				nil,
			).FetchSource(t.Context(), collectorpkg.SourceRequest{Connection: sourceEntry(tt.cfg)})
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

// TestAuthFromSecret проверяет авторизацию секретом узла.
func TestAuthFromSecret(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name — название сценария авторизации секретом.
		name string
		// options — настройки авторизации узла.
		options string
		// value — значение тестового секрета.
		value string
		// check проверяет заголовки запроса с секретом.
		check func(t *testing.T, r *http.Request)
	}{
		{"default bearer", ``, "t0k", func(t *testing.T, r *http.Request) {
			t.Helper()
			assert.Equal(t, "Bearer t0k", r.Header.Get(httplib.Authorization))
		}},
		{
			"basic",
			`{"auth":"basic"}`,
			"user:pa:ss",
			func(t *testing.T, r *http.Request) {
				t.Helper()

				u, p, _ := r.BasicAuth()
				assert.Equal(t, "user", u)
				assert.Equal(t, "pa:ss", p)
			},
		},
		{
			"header",
			`{"auth":"header","auth_header":"X-Api-Key"}`,
			"k3y",
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Equal(t, "k3y", r.Header.Get(httplib.XAPIKey))
				assert.Empty(t, r.Header.Get(httplib.Authorization))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got *http.Request

			srv, _ := newServer(
				t,
				func(w http.ResponseWriter, r *http.Request) {
					got = r
					jsonReply(`[]`)(w, r)
				},
			)
			// Секрет узла перекрывает конфиг.
			cfg := Config{
				BaseURL: srv.URL, Auth: "bearer", Token: "config-token",
			}
			c := New(fakeSecrets{"sec": local(tt.value)})

			_, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
				Connection: sourceEntry(
					cfg,
				),
				Secret:  "sec",
				Options: []byte(tt.options),
			})
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

// TestSecretUnavailable проверяет отказ при отсутствии запрошенного секрета.
func TestSecretUnavailable(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))

	_, err := New(
		fakeSecrets{},
	).FetchSource(t.Context(), collectorpkg.SourceRequest{CardUUID: srv.URL, Secret: "missing"})
	require.ErrorContains(t, err, "missing")

	_, err = New(
		nil,
	).FetchSource(t.Context(), collectorpkg.SourceRequest{CardUUID: srv.URL, Secret: "sec"})
	require.ErrorContains(t, err, "sec")

	assert.Zero(t, calls.Load())
}

// TestNon2xx проверяет ошибку для HTTP-ответа вне диапазона 2xx.
func TestNon2xx(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)

		_, _ = w.Write([]byte("internal error " + strings.Repeat("x", 1000)))
	})

	_, err := New(
		nil,
	).FetchSource(t.Context(), collectorpkg.SourceRequest{CardUUID: srv.URL + "/p", Params: map[string]string{"api_key": "qwerty"}})
	require.ErrorContains(t, err, "500")
	require.ErrorContains(t, err, "internal error")
	assert.NotContains(t, err.Error(), "qwerty")
	assert.Less(t, len(err.Error()), 700)
}

// TestSecretRedactedInError проверяет удаление значения секрета из текста ошибки.
func TestSecretRedactedInError(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)

		_, _ = w.Write([]byte("bad token t0k and cfg-token"))
	})
	cfg := Config{
		BaseURL: srv.URL, Auth: "bearer", Token: "cfg-token",
	}
	c := New(fakeSecrets{"sec": local("t0k")})

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{Connection: sourceEntry(cfg), Secret: "sec"},
	)
	require.ErrorContains(t, err, "401")
	require.ErrorContains(t, err, "bad token *** and ***")
}

func TestBasicAuthRedactedBeforeErrorTruncation(t *testing.T) {
	t.Parallel()

	const credential = "dTp6IQ==" // Строка Basic для тестовых учётных данных.

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(
			t,
			"Basic "+credential,
			r.Header.Get(httplib.Authorization),
		)
		w.WriteHeader(http.StatusUnauthorized)

		prefix := "receiver showed " + credential + " and z! "
		body := prefix + strings.Repeat(
			".",
			errBodyLimit-2-len(prefix),
		) + credential

		_, _ = w.Write([]byte(body))
	})
	cfg := Config{
		BaseURL: srv.URL, Auth: "basic", User: "u", Password: "z!",
	}
	c := New(nil)

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{Connection: sourceEntry(cfg)},
	)
	require.ErrorContains(t, err, "receiver showed *** and ***")
	require.NotContains(t, err.Error(), credential[:2])
}

func TestOversizedErrorBodyReportsOnlyStatus(t *testing.T) {
	old := maxBody

	maxBody = 6
	t.Cleanup(func() { maxBody = old })

	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)

		_, _ = w.Write([]byte("info QZ!"))
	})
	cfg := Config{
		BaseURL: srv.URL, Auth: "bearer", Token: "QZ!",
	}
	c := New(nil)

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{Connection: sourceEntry(cfg)},
	)
	require.EqualError(t, err, "http "+srv.URL+"/: status 401")
}

// TestBodyLimit проверяет ограничение размера тела HTTP-ответа.
func TestBodyLimit(t *testing.T) {
	old := maxBody

	maxBody = 10
	t.Cleanup(func() { maxBody = old })

	srv, _ := newServer(t, jsonReply(`[1,2,3,4,5,6,7,8]`))

	_, err := New(
		nil,
	).FetchSource(t.Context(), collectorpkg.SourceRequest{CardUUID: srv.URL})
	require.ErrorContains(t, err, "exceeds 50 MB")
}

// TestUnknownContentType проверяет отказ для неподдерживаемого типа ответа.
func TestUnknownContentType(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httplib.ContentType, "text/html")

		_, _ = w.Write([]byte("<html>"))
	})
	c := New(nil)

	_, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{CardUUID: srv.URL},
	)
	require.ErrorContains(t, err, "text/html")

	rows, err := c.FetchSource(
		t.Context(),
		collectorpkg.SourceRequest{
			CardUUID: srv.URL,
			Options:  []byte(`{"format":"csv"}`),
		},
	)
	require.NoError(t, err)
	assert.Empty(t, rows.Rows)
}

// TestCrossHostRedirectKeepsSecret проверяет запрет перенаправления на чужой хост с секретом.
func TestCrossHostRedirectKeepsSecret(t *testing.T) {
	t.Parallel()

	evil, evilCalls := newServer(t, jsonReply(`[]`))
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	})

	c := New(fakeSecrets{"k": local("k3y")})

	_, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
		CardUUID: srv.URL,
		Options:  []byte(`{"auth":"header","auth_header":"X-Api-Key"}`),
		Secret:   "k",
	})
	require.ErrorContains(t, err, "302")
	assert.Zero(t, evilCalls.Load())
}

// TestErrorChainKept проверяет сохранение ошибки отмены контекста в цепочке ошибок.
func TestErrorChainKept(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := New(
		nil,
	).FetchSource(ctx, collectorpkg.SourceRequest{CardUUID: srv.URL})
	require.ErrorIs(t, err, context.Canceled)
}

// TestSecretHostBinding проверяет привязку секрета к хосту назначения.
func TestSecretHostBinding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name — проверяемая привязка секрета к хосту.
		name string
		// host вычисляет разрешённый хост секрета.
		host func(srvHost string) string
		// wantErr — ожидается ли отказ при несовпадении хоста.
		wantErr bool
	}{
		{"other host", func(string) string { return "billing.local" }, true},
		{
			"same host with port",
			strings.ToUpper,
			false,
		},
		{"same host without port", func(h string) string {
			return strings.Split(h, ":")[0]
		}, false},
		{"other port", func(string) string { return "127.0.0.1:1" }, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv, calls := newServer(t, jsonReply(`[]`))
			u, err := url.Parse(srv.URL)
			require.NoError(t, err)

			c := New(fakeSecrets{
				"sec": {"t0k", tt.host(u.Host)},
			})

			_, err = c.FetchSource(t.Context(), collectorpkg.SourceRequest{
				CardUUID: srv.URL, Secret: "sec",
			})

			if tt.wantErr {
				require.ErrorContains(
					t, err,
					`secret "sec" is bound to host`,
				)
				require.ErrorContains(t, err, u.Host)
				assert.Zero(t, calls.Load())

				return
			}

			require.NoError(t, err)
			assert.Equal(t, int32(1), calls.Load())
		})
	}
}

// TestSameHostRedirect проверяет разрешение перенаправления только в пределах хоста и схемы.
func TestSameHostRedirect(t *testing.T) {
	t.Parallel()

	via := []*http.Request{{URL: &url.URL{Scheme: "https", Host: "a.example"}}}

	tests := []struct {
		// name — проверяемое перенаправление.
		name string
		// to — целевой адрес перенаправления.
		to url.URL
		// want — ожидаемая ошибка политики перенаправлений.
		want error
	}{
		{
			"same scheme and host",
			url.URL{Scheme: "https", Host: "a.example"},
			nil,
		},
		{
			"https to http",
			url.URL{Scheme: "http", Host: "a.example"},
			http.ErrUseLastResponse,
		},
		{
			"other host",
			url.URL{Scheme: "https", Host: "b.example"},
			http.ErrUseLastResponse,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(
				t,
				tt.want,
				httplib.SameHostRedirect(&http.Request{URL: &tt.to}, via),
			)
		})
	}

	up := []*http.Request{{URL: &url.URL{Scheme: "http", Host: "a.example"}}}
	require.Equal(
		t,
		http.ErrUseLastResponse,
		httplib.SameHostRedirect(
			&http.Request{URL: &url.URL{Scheme: "https", Host: "a.example"}},
			up,
		),
	)
}

func TestFetchSourceNamedSnapshot(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
		assert.Equal(t, "/base/api/items", r.URL.Path)
		assert.Equal(t, "2026-10-01", r.URL.Query().Get("from"))
		assert.Equal(
			t,
			"Bearer connection-token",
			r.Header.Get(httplib.Authorization),
		)
		assert.Equal(t, "application/json", r.Header.Get(httplib.Accept))

		jsonReply(`[{"z":{"b":1,"a":null},"a":true}]`)(w, r)
	})
	c := New(nil)
	got, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.HTTP, Name: "billing",
			Config: Config{
				BaseURL: srv.URL + "/base",
				Auth:    "bearer",
				Token:   "connection-token",
				Headers: map[string]string{httplib.Accept: "text/csv"},
			},
		},
		Query:   "/api/items",
		Params:  map[string]string{"from": "2026-10-01"},
		Options: []byte(`{"headers":{"accept":"application/json"}}`),
	})
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "z.b", Type: table.Integer},
		{Name: "z.a", Type: table.String},
		{Name: "a", Type: table.Boolean},
	}, got.Columns)
	require.Equal(t, [][]any{{int64(1), nil, true}}, got.Rows)
}

func TestFetchSourceSecret(t *testing.T) {
	headers := make(chan http.Header, 1)
	srv, calls := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		headers <- r.Header

		assert.Equal(t, "/v1/stats", r.URL.Path)
		assert.Equal(t, "z=1&a=%20", r.URL.RawQuery)

		jsonReply(`[]`)(w, r)
	})
	c := New(fakeSecrets{"key": local("reader:password")})
	req := collectorpkg.SourceRequest{
		CardUUID: srv.URL + "/v1/stats?z=1&a=%20",
		Secret:   "key",
	}

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		"Bearer reader:password",
		(<-headers).Get(httplib.Authorization),
	)

	req.Options = []byte(`{"auth":"basic"}`)
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		"Basic cmVhZGVyOnBhc3N3b3Jk",
		(<-headers).Get(httplib.Authorization),
	)

	req.CardUUID = ""
	req.Connection = connection.Entry{
		Kind: connection.HTTP,
		Name: "billing",
		Config: Config{
			BaseURL:    srv.URL,
			Auth:       "header",
			AuthHeader: httplib.XLegacyKey,
			Token:      "legacy-token",
			Headers: map[string]string{
				httplib.Authorization: "old-token",
				httplib.XLegacyKey:    "old-token",
			},
		},
	}
	req.Query = "/v1/stats?z=1&a=%20"
	req.Options = []byte(`{"auth":"header","auth_header":"X-Api-Key"}`)
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	got := <-headers
	require.Equal(t, "reader:password", got.Get(httplib.XAPIKey))
	require.Empty(t, got.Get(httplib.Authorization))
	require.Empty(t, got.Get(httplib.XLegacyKey))

	req.BoundSecret = &collectorpkg.SourceSecret{
		Value: "queued-token",
		Host:  local("").host,
	}
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "queued-token", (<-headers).Get(httplib.XAPIKey))

	req.BoundSecret = nil
	req.Secret = "missing"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "missing")

	req.Secret = ""
	req.Connection = connection.Entry{}
	req.CardUUID = "billingg"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "absolute")

	req.CardUUID = strings.Replace(srv.URL, "://", "://user:pass@", 1)
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "without userinfo")
	require.EqualValues(t, 4, calls.Load())
}

func TestLinkedHTTPSecret(t *testing.T) {
	t.Parallel()

	headers := make(chan http.Header, 1)
	srv, calls := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		headers <- r.Header

		jsonReply("[]")(w, r)
	})
	c := New(
		fakeSecrets{
			"linked": local("reader:password"),
			"node":   local("override"),
		},
	)

	for _, tc := range []struct {
		mode, explicit, auth, header string
	}{
		{"bearer", "", "Bearer reader:password", ""},
		{"basic", "", "Basic cmVhZGVyOnBhc3N3b3Jk", ""},
		{"header", "", "", "reader:password"},
		{"header", "node", "Bearer override", ""},
	} {
		entry := sourceEntry(
			Config{
				BaseURL:    srv.URL,
				Auth:       tc.mode,
				AuthHeader: httplib.XAPIKey,
			},
		)

		entry.HTTPSecretName = "linked"

		_, err := c.FetchSource(
			t.Context(),
			collectorpkg.SourceRequest{Connection: entry, Secret: tc.explicit},
		)
		require.NoError(t, err)

		got := <-headers
		require.Equal(t, tc.auth, got.Get(httplib.Authorization))
		require.Equal(t, tc.header, got.Get(httplib.XAPIKey))
	}

	entry := sourceEntry(Config{BaseURL: srv.URL, Auth: "bearer"})

	entry.HTTPSecretName = "linked"

	_, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: entry,
		BoundSecret: &collectorpkg.SourceSecret{
			Value: "wrong-port",
			Host:  "127.0.0.1:1",
		},
	})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "wrong-port")
	require.EqualValues(t, 4, calls.Load())
}
