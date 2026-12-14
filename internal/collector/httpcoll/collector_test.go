package httpcoll

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	collectorpkg "support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/models"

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
		w.Header().Set("Content-Type", "application/json")

		_, _ = w.Write([]byte(body))
	}
}

// newColl создаёт сборщик для теста и требует успешной проверки настроек.
func newColl(t *testing.T, cfgs map[string]Config, s SecretGetter) *Collector {
	t.Helper()

	c, err := New(cfgs, s, slog.Default())
	require.NoError(t, err)

	return c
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
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")

		jsonReply(`[]`)(w, r)
	})

	cfg := Config{BaseURL: srv.URL, Auth: "bearer", Token: "initial-token"}
	provider := testProvider(func(
		_ context.Context, kind connection.Kind, name string,
	) (connection.Entry, error) {
		require.Equal(t, connection.HTTP, kind)
		require.Equal(t, "billing", name)

		return connection.Entry{Config: cfg}, nil
	})
	collector := NewWithProvider(provider, nil, slog.Default())

	_, err := collector.Fetch(t.Context(), "billing", "/report", nil)
	require.NoError(t, err)
	require.Equal(t, "Bearer initial-token", <-auth)

	cfg.Token = "updated-token"
	_, err = collector.Fetch(t.Context(), "billing", "/report", nil)
	require.NoError(t, err)
	require.Equal(t, "Bearer updated-token", <-auth)
}

func TestDirectURLRequiresConnectionNotFound(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))
	backendErr := errors.New("backend unavailable")
	direct := srv.URL + "/report?key=private-value"
	errLookup := fmt.Errorf(
		"lookup %q yielded private-value: %w",
		direct,
		backendErr,
	)

	provider := testProvider(func(
		_ context.Context, kind connection.Kind, name string,
	) (connection.Entry, error) {
		require.Equal(t, connection.HTTP, kind)
		require.Equal(t, direct, name)

		return connection.Entry{}, errLookup
	})
	collector := NewWithProvider(provider, nil, slog.Default())

	_, err := collector.Fetch(t.Context(), direct, "", nil)
	require.ErrorIs(t, err, backendErr)
	require.NotContains(t, err.Error(), "private-value")
	require.NotContains(t, err.Error(), direct)
	require.Zero(t, calls.Load())

	errLookup = connection.ErrNotFound
	_, err = collector.Fetch(t.Context(), direct, "", nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
}

// TestConfigSourceURL проверяет построение адреса запроса из именованного HTTP-источника.
func TestConfigSourceURL(t *testing.T) {
	t.Parallel()

	var got *http.Request

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		jsonReply(`[{"id":1}]`)(w, r)
	})
	c := newColl(t, map[string]Config{"billing": {BaseURL: srv.URL + "/"}}, nil)

	rows, err := c.Fetch(
		t.Context(),
		"billing",
		"/api/items?x=1",
		map[string]string{"from": "2026-10-01"},
	)
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{{"id": float64(1)}}, rows)
	assert.Equal(t, "/api/items", got.URL.Path)
	assert.Equal(t, "1", got.URL.Query().Get("x"))
	assert.Equal(t, "2026-10-01", got.URL.Query().Get("from"))
	assert.Equal(t, http.MethodGet, got.Method)
}

// TestAbsoluteURL проверяет запрос к абсолютному URL без настройки источника.
func TestAbsoluteURL(t *testing.T) {
	t.Parallel()

	var path string

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		jsonReply(`{"a":1}`)(w, r)
	})
	c := newColl(t, nil, nil)

	_, err := c.Fetch(t.Context(), srv.URL+"/v1/stats", "", nil)
	require.NoError(t, err)
	assert.Equal(t, "/v1/stats", path)
}

// TestUnknownSource проверяет отказ для неизвестного имени источника.
func TestUnknownSource(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))
	c := newColl(t, map[string]Config{"billing": {BaseURL: srv.URL}}, nil)

	_, err := c.Fetch(t.Context(), "billingg", "/x", nil)
	require.ErrorContains(t, err, "billingg")
	assert.Zero(t, calls.Load())
}

// TestHeadersOverride проверяет приоритет заголовков карточки над заголовками источника.
func TestHeadersOverride(t *testing.T) {
	t.Parallel()

	var accept, extra string

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		accept, extra = r.Header.Get("Accept"), r.Header.Get("X-Extra")
		jsonReply(`[]`)(w, r)
	})
	c := newColl(t, map[string]Config{"s": {
		BaseURL: srv.URL,
		Headers: map[string]string{"Accept": "text/csv", "X-Extra": "1"},
	}}, nil)

	_, err := c.FetchCard(t.Context(), models.Card{
		CardUUID: "s",
		Options:  []byte(`{"headers":{"Accept":"application/json"}}`),
	})
	require.NoError(t, err)
	assert.Equal(t, "application/json", accept)
	assert.Equal(t, "1", extra)
}

// TestBadOptions проверяет отклонение неверных настроек HTTP-карточки.
func TestBadOptions(t *testing.T) {
	t.Parallel()

	srv, calls := newServer(t, jsonReply(`[]`))
	c := newColl(t, nil, nil)

	for opts, want := range map[string]string{
		`{"fromat":"csv"}`:   "fromat",
		`{"format":"html"}`:  "html",
		`{"auth":"digest"}`:  "digest",
		`{"delimiter":";;"}`: "delimiter",
		`{"timeout":"soon"}`: "soon",
	} {
		_, err := c.FetchCard(
			t.Context(),
			models.Card{CardUUID: srv.URL, Options: []byte(opts)},
		)
		require.ErrorContains(t, err, want)
	}

	assert.Zero(t, calls.Load())

	_, err := c.FetchCard(
		t.Context(),
		models.Card{CardUUID: srv.URL, Options: []byte(`{}`)},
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
			"bearer",
			Config{Auth: "bearer", Token: "t0ken"},
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Equal(t, "Bearer t0ken", r.Header.Get("Authorization"))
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
			Config{Auth: "header", AuthHeader: "X-Api-Key", Token: "k3y!"},
			func(t *testing.T, r *http.Request) {
				t.Helper()
				assert.Equal(t, "k3y!", r.Header.Get("X-Api-Key"))
				assert.Empty(t, r.Header.Get("Authorization"))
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

			_, err := newColl(
				t,
				map[string]Config{"s": tt.cfg},
				nil,
			).Fetch(t.Context(), "s", "", nil)
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

// TestAuthFromSecret проверяет авторизацию секретом карточки.
func TestAuthFromSecret(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name — название сценария авторизации секретом.
		name string
		// options — настройки авторизации карточки.
		options string
		// value — значение тестового секрета.
		value string
		// check проверяет заголовки запроса с секретом.
		check func(t *testing.T, r *http.Request)
	}{
		{"default bearer", ``, "t0k", func(t *testing.T, r *http.Request) {
			t.Helper()
			assert.Equal(t, "Bearer t0k", r.Header.Get("Authorization"))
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
				assert.Equal(t, "k3y", r.Header.Get("X-Api-Key"))
				assert.Empty(t, r.Header.Get("Authorization"))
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
			// Секрет карточки перекрывает конфиг.
			c := newColl(t, map[string]Config{"s": {
				BaseURL: srv.URL, Auth: "bearer", Token: "config-token",
			}}, fakeSecrets{"sec": local(tt.value)})

			_, err := c.FetchCard(t.Context(), models.Card{
				CardUUID: "s", Secret: "sec", Options: []byte(tt.options),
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

	_, err := newColl(
		t,
		nil,
		fakeSecrets{},
	).FetchCard(t.Context(), models.Card{CardUUID: srv.URL, Secret: "missing"})
	require.ErrorContains(t, err, "missing")

	_, err = newColl(
		t,
		nil,
		nil,
	).FetchCard(t.Context(), models.Card{CardUUID: srv.URL, Secret: "sec"})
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

	_, err := newColl(
		t,
		nil,
		nil,
	).Fetch(t.Context(), srv.URL+"/p", "", map[string]string{"api_key": "qwerty"})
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
	c := newColl(t, map[string]Config{"s": {
		BaseURL: srv.URL, Auth: "bearer", Token: "cfg-token",
	}}, fakeSecrets{"sec": local("t0k")})

	_, err := c.FetchCard(
		t.Context(),
		models.Card{CardUUID: "s", Secret: "sec"},
	)
	require.ErrorContains(t, err, "401")
	require.ErrorContains(t, err, "bad token *** and ***")
}

func TestBasicAuthRedactedBeforeErrorTruncation(t *testing.T) {
	t.Parallel()

	const credential = "dTp6IQ==" // Строка Basic для тестовых учётных данных.

	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Basic "+credential, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)

		prefix := "receiver showed " + credential + " and z! "
		body := prefix + strings.Repeat(
			".",
			errBodyLimit-2-len(prefix),
		) + credential

		_, _ = w.Write([]byte(body))
	})
	c := newColl(t, map[string]Config{"s": {
		BaseURL: srv.URL, Auth: "basic", User: "u", Password: "z!",
	}}, nil)

	_, err := c.Fetch(t.Context(), "s", "", nil)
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
	c := newColl(t, map[string]Config{"s": {
		BaseURL: srv.URL, Auth: "bearer", Token: "QZ!",
	}}, nil)

	_, err := c.Fetch(t.Context(), "s", "", nil)
	require.EqualError(t, err, "http "+srv.URL+"/: status 401")
}

// TestBodyLimit проверяет ограничение размера тела HTTP-ответа.
func TestBodyLimit(t *testing.T) {
	old := maxBody

	maxBody = 10
	t.Cleanup(func() { maxBody = old })

	srv, _ := newServer(t, jsonReply(`[1,2,3,4,5,6,7,8]`))

	_, err := newColl(t, nil, nil).Fetch(t.Context(), srv.URL, "", nil)
	require.ErrorContains(t, err, "exceeds 50 MB")
}

// TestUnknownContentType проверяет отказ для неподдерживаемого типа ответа.
func TestUnknownContentType(t *testing.T) {
	t.Parallel()

	srv, _ := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")

		_, _ = w.Write([]byte("<html>"))
	})
	c := newColl(t, nil, nil)

	_, err := c.Fetch(t.Context(), srv.URL, "", nil)
	require.ErrorContains(t, err, "text/html")

	rows, err := c.FetchCard(
		t.Context(),
		models.Card{CardUUID: srv.URL, Options: []byte(`{"format":"csv"}`)},
	)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// TestNewValidation проверяет неверные адреса и способы авторизации при создании сборщика.
func TestNewValidation(t *testing.T) {
	t.Parallel()

	for name, cfg := range map[string]Config{
		"empty url":      {},
		"relative url":   {BaseURL: "/api"},
		"ftp":            {BaseURL: "ftp://x.local"},
		"no host":        {BaseURL: "http://"},
		"bad auth":       {BaseURL: "http://x.local", Auth: "digest"},
		"header no name": {BaseURL: "http://x.local", Auth: "header"},
	} {
		_, err := New(map[string]Config{"s": cfg}, nil, slog.Default())
		require.Error(t, err, name)
	}

	_, err := New(
		map[string]Config{"s": {BaseURL: "https://x.local", Auth: "basic"}},
		nil,
		slog.Default(),
	)
	require.NoError(t, err)
}

// TestCrossHostRedirectKeepsSecret проверяет запрет перенаправления на чужой хост с секретом.
func TestCrossHostRedirectKeepsSecret(t *testing.T) {
	t.Parallel()

	evil, evilCalls := newServer(t, jsonReply(`[]`))
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	})

	c := newColl(t, nil, fakeSecrets{"k": local("k3y")})

	_, err := c.FetchCard(t.Context(), models.Card{
		CardUUID: srv.URL,
		Options:  []byte(`{"auth":"header","auth_header":"X-Api-Key"}`),
		Secret:   "k",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "302")

	_, err = c.FetchSource(t.Context(), collectorpkg.SourceRequest{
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

	_, err := newColl(t, nil, nil).Fetch(ctx, srv.URL, "", nil)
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

			c := newColl(t, nil, fakeSecrets{
				"sec": {"t0k", tt.host(u.Host)},
			})

			_, err = c.FetchCard(t.Context(), models.Card{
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
				sameHostRedirect(&http.Request{URL: &tt.to}, via),
			)
		})
	}

	up := []*http.Request{{URL: &url.URL{Scheme: "http", Host: "a.example"}}}
	require.Equal(
		t,
		http.ErrUseLastResponse,
		sameHostRedirect(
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
			r.Header.Get("Authorization"),
		)
		assert.Equal(t, "application/json", r.Header.Get("Accept"))

		jsonReply(`[{"z":{"b":1,"a":null},"a":true}]`)(w, r)
	})
	c := NewWithProvider(nil, nil, slog.Default())
	got, err := c.FetchSource(t.Context(), collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.HTTP, Name: "billing",
			Config: Config{
				BaseURL: srv.URL + "/base",
				Auth:    "bearer",
				Token:   "connection-token",
				Headers: map[string]string{"Accept": "text/csv"},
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
	c := NewWithProvider(
		nil,
		fakeSecrets{"key": local("reader:password")},
		slog.Default(),
	)
	req := collectorpkg.SourceRequest{
		CardUUID: srv.URL + "/v1/stats?z=1&a=%20",
		Secret:   "key",
	}

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "Bearer reader:password", (<-headers).Get("Authorization"))

	req.Options = []byte(`{"auth":"basic"}`)
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		"Basic cmVhZGVyOnBhc3N3b3Jk",
		(<-headers).Get("Authorization"),
	)

	req.CardUUID = ""
	req.Connection = connection.Entry{
		Kind: connection.HTTP,
		Name: "billing",
		Config: Config{
			BaseURL:    srv.URL,
			Auth:       "header",
			AuthHeader: "X-Legacy-Key",
			Token:      "legacy-token",
			Headers: map[string]string{
				"Authorization": "old-token",
				"X-Legacy-Key":  "old-token",
			},
		},
	}
	req.Query = "/v1/stats?z=1&a=%20"
	req.Options = []byte(`{"auth":"header","auth_header":"X-Api-Key"}`)
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	got := <-headers
	require.Equal(t, "reader:password", got.Get("X-Api-Key"))
	require.Empty(t, got.Get("Authorization"))
	require.Empty(t, got.Get("X-Legacy-Key"))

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
	require.EqualValues(t, 3, calls.Load())
}
