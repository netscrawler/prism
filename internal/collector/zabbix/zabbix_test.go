package zabbix

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestSource возвращает снимок тестового сервера и счётчик запросов.
func newTestSource(
	t *testing.T,
	h http.HandlerFunc,
) (collector.SourceRequest, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			h(w, r)
		}),
	)
	t.Cleanup(srv.Close)

	return collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Zabbix,
			Name: "z",
			Config: Config{
				URL:     srv.URL + "/",
				Token:   "secret",
				Timeout: 5 * time.Second,
			},
		},
	}, &calls
}

// reply создаёт обработчик с указанным результатом JSON-RPC.
func reply(result string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(`{"jsonrpc":"2.0","result":` + result + `,"id":1}`),
		)
	}
}

// TestRequestShape проверяет путь, заголовки и тело запроса JSON-RPC.
func TestRequestShape(t *testing.T) {
	c := New(slog.Default())
	req, calls := newTestSource(
		t,
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api_jsonrpc.php", r.URL.Path)
			assert.Equal(
				t,
				"Bearer secret",
				r.Header.Get(httplib.Authorization),
			)
			assert.Equal(
				t,
				"application/json-rpc",
				r.Header.Get(httplib.ContentType),
			)

			b, _ := io.ReadAll(r.Body)
			assert.JSONEq(
				t,
				`{"jsonrpc":"2.0","method":"problem.get","params":{"severities":[4,5]},"id":1}`,
				string(b),
			)
			reply("[]")(w, r)
		},
	)

	req.Query = `{"method":"problem.get","params":{"severities":[4,5]}}`

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
}

func TestFetchSourceRedactsSnapshotToken(t *testing.T) {
	const token = "Qz"

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api_jsonrpc.php", r.URL.Path)
			calls.Add(1)
			assert.Equal(
				t,
				"Bearer "+token,
				r.Header.Get(httplib.Authorization),
			)
			w.WriteHeader(http.StatusBadRequest)

			prefix := "receiver showed " + token + " "
			body := prefix + strings.Repeat(".", 199-len(prefix)) + token

			_, _ = w.Write([]byte(body))
		}),
	)
	defer srv.Close()

	_, err := New(
		slog.Default(),
	).FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Zabbix, Name: "prod",
			Config: Config{URL: srv.URL, Token: token},
		},
		Query: `{"method":"host.get"}`,
	})
	require.ErrorContains(t, err, "receiver showed ***")
	require.NotContains(t, err.Error(), token[:1])
	require.EqualValues(t, 1, calls.Load())
}

// TestRejectedWithoutRequest проверяет отказ для запрещённого метода до отправки запроса.
func TestRejectedWithoutRequest(t *testing.T) {
	c := New(slog.Default())
	req, calls := newTestSource(t, reply("[]"))

	req.Query = `{"method":"host.delete","params":["10084"]}`

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "host.delete")

	// Zabbix берёт только первые два сегмента: host.delete.get выполнил бы host.delete.
	for _, m := range []string{"host.delete.get", ".get", "host..get", "HOST.GET"} {
		req.Query = `{"method":"` + m + `","params":{}}`
		_, err = c.FetchSource(t.Context(), req)
		require.ErrorContains(t, err, "forbidden", m)
	}

	req.Query = `{"method":"host.get","params":{},"extra":1}`
	_, err = c.FetchSource(t.Context(), req)
	require.Error(t, err)

	req.Query = `{"method":"host.get"} {"x":1}`
	_, err = c.FetchSource(t.Context(), req)
	require.Error(t, err)

	req.Query = `{"params":{}}`
	_, err = c.FetchSource(t.Context(), req)
	require.Error(t, err)

	require.Zero(t, calls.Load())
}

// TestSubstitution проверяет подстановку именованных параметров в JSON-запрос.
func TestSubstitution(t *testing.T) {
	var got map[string]any

	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(b, &got))
		reply("[]")(w, r)
	})

	req.Query = `{"method":"host.get","params":{"groupids":["${group}"]}}`
	req.Params = map[string]string{"group": "15"}

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"groupids": []any{"15"}}, got["params"])

	req.Query = `{"method":"host.get","params":{"search":{"name":"${q}"}}}`
	req.Params = map[string]string{"q": `a", "x": "1`}
	_, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		map[string]any{
			"search": map[string]any{"name": `a", "x": "1`},
		},
		got["params"],
	)
}

// TestMissingPlaceholder проверяет ошибку при отсутствии значения параметра.
func TestMissingPlaceholder(t *testing.T) {
	c := New(slog.Default())
	req, calls := newTestSource(t, reply("[]"))

	req.Query = `{"method":"host.get","params":{"host":"${host}"}}`

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "host")
	require.Zero(t, calls.Load())
}

// TestNumberLiteralKept проверяет сохранение числовых литералов JSON-запроса.
func TestNumberLiteralKept(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(b), `"time_from":1729700000`)
		reply("[]")(w, r)
	})

	req.Query = `{"method":"problem.get","params":{"time_from":1729700000}}`

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
}

// TestFlattenNested проверяет разворачивание вложенных объектов ответа.
func TestFlattenNested(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, reply(
		`[{"eventid":"1","severity":"4","hosts":[{"host":"db1"}],"tags":[{"tag":"svc","value":"api"}]}]`,
	))

	req.Query = `{"method":"problem.get","params":{}}`

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "eventid", Type: table.String},
		{Name: "severity", Type: table.String},
		{Name: "hosts.0.host", Type: table.String},
		{Name: "tags.0.tag", Type: table.String},
		{Name: "tags.0.value", Type: table.String},
	}, got.Columns)
	require.Equal(t, [][]any{{"1", "4", "db1", "svc", "api"}}, got.Rows)
}

// TestScalarObjectEmptyAndNumber проверяет преобразование скаляров, объектов и пустых результатов.
func TestScalarObjectEmptyAndNumber(t *testing.T) {
	q := `{"method":"host.get","params":{}}`

	c := New(slog.Default())
	req, _ := newTestSource(t, reply(`"42"`))

	req.Query = q

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{{Name: "result", Type: table.String}},
		got.Columns,
	)
	require.Equal(t, [][]any{{"42"}}, got.Rows)

	req, _ = newTestSource(t, reply(`{"a":{"b":"c"}}`))
	req.Query = q
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{{Name: "a.b", Type: table.String}},
		got.Columns,
	)
	require.Equal(t, [][]any{{"c"}}, got.Rows)

	req, _ = newTestSource(t, reply(`[]`))
	req.Query = q
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Empty(t, got.Rows)

	req, _ = newTestSource(t, reply(`[{"n":5}]`))
	req.Query = q
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{{Name: "n", Type: table.Integer}},
		got.Columns,
	)
	require.Equal(t, [][]any{{int64(5)}}, got.Rows)
}

// TestRPCError проверяет передачу ошибки Zabbix API.
func TestRPCError(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(
				`{"jsonrpc":"2.0","error":{"code":-32602,"message":"Invalid params.",` +
					`"data":"Invalid parameter \"/\": unexpected parameter \"foo\"."},"id":1}`,
			),
		)
	})

	req.Query = `{"method":"problem.get","params":{"foo":1}}`

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "Invalid params.")
	require.ErrorContains(t, err, "unexpected parameter")
	require.NotContains(t, err.Error(), "secret")
}

// TestHTTP502 проверяет обработку ошибки HTTP-сервера.
func TestHTTP502(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)

		_, _ = w.Write([]byte("<html>Bad Gateway</html>"))
	})

	req.Query = `{"method":"host.get","params":{}}`

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "502")
}

// TestUnknownSource проверяет отказ для неизвестного источника.
func TestUnknownSource(t *testing.T) {
	_, err := New(
		slog.Default(),
	).FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{Kind: connection.Zabbix, Name: "nope"},
		Query:      `{"method":"host.get"}`,
	})
	require.ErrorContains(t, err, "nope")
}

// TestConnectionValidation проверяет обязательность адреса и токена источника.
func TestConnectionValidation(t *testing.T) {
	err := connection.Zabbix.Validate(Config{Token: "t"}, nil)
	require.ErrorContains(t, err, `url is not set`)

	err = connection.Zabbix.Validate(Config{URL: "http://x"}, nil)
	require.ErrorContains(t, err, `token is not set`)
}

func TestFetchSourceSnapshot(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			assert.Equal(
				t,
				"Bearer snapshot-token",
				r.Header.Get(httplib.Authorization),
			)

			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":[
			{"z":{"b":1,"a":null},"l":[{"d":true,"c":2}]},
			{"z":{"f":"value"},"a":9007199254740993}]}`)
		}),
	)

	defer server.Close()

	c := New(slog.New(slog.DiscardHandler))
	req := collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Zabbix, Name: "snapshot",
			Config: Config{URL: server.URL, Token: "snapshot-token"},
		},
	}

	for _, bad := range []string{`[]`, `{"method":"host.get","extra":true}`, `{"method":"host.delete.get"}`, `{"Method":"host.get"}`} {
		req.Query = bad

		_, err := c.FetchSource(t.Context(), req)
		require.Error(t, err, bad)
	}

	require.Zero(t, calls.Load())

	req.Query = `{"method":"host.get","params":{}}`

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "z.b", Type: table.Integer},
		{Name: "z.a", Type: table.String},
		{Name: "l.0.d", Type: table.Boolean},
		{Name: "l.0.c", Type: table.Integer},
		{Name: "z.f", Type: table.String},
		{Name: "a", Type: table.Integer},
	}, got.Columns)
	require.Equal(t, [][]any{
		{int64(1), nil, true, int64(2), nil, nil},
		{nil, nil, nil, nil, "value", int64(9007199254740993)},
	}, got.Rows)
	require.EqualValues(t, 1, calls.Load())
}
