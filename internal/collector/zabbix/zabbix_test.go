package zabbix

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestCollector создаёт сборщик с тестовым HTTP-сервером и счётчиком запросов.
func newTestCollector(
	t *testing.T,
	h http.HandlerFunc,
) (*Collector, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			h(w, r)
		}),
	)
	t.Cleanup(srv.Close)

	c, err := New(map[string]Config{
		"z": {URL: srv.URL + "/", Token: "secret", Timeout: 5 * time.Second},
	}, slog.Default())
	require.NoError(t, err)

	return c, &calls
}

// reply создаёт обработчик с указанным результатом JSON-RPC.
func reply(result string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(`{"jsonrpc":"2.0","result":` + result + `,"id":1}`),
		)
	}
}

// fetch выполняет тестовый запрос к источнику Zabbix.
func fetch(
	c *Collector,
	query string,
	params map[string]string,
) ([]map[string]any, error) {
	return c.Fetch(context.Background(), "z", query, params)
}

// TestRequestShape проверяет путь, заголовки и тело запроса JSON-RPC.
func TestRequestShape(t *testing.T) {
	c, calls := newTestCollector(
		t,
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api_jsonrpc.php", r.URL.Path)
			assert.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
			assert.Equal(
				t,
				"application/json-rpc",
				r.Header.Get("Content-Type"),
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

	_, err := fetch(
		c,
		`{"method":"problem.get","params":{"severities":[4,5]}}`,
		nil,
	)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
}

type testProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (p testProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return p(ctx, kind, name)
}

func TestFetchUsesProvider(t *testing.T) {
	const token = "Qz"

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api_jsonrpc.php", r.URL.Path)
			assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusBadRequest)

			prefix := "receiver showed " + token + " "
			body := prefix + strings.Repeat(".", 199-len(prefix)) + token

			_, _ = w.Write([]byte(body))
		}),
	)
	defer srv.Close()

	var calls int

	p := testProvider(
		func(_ context.Context, kind connection.Kind, name string) (connection.Entry, error) {
			require.Equal(t, connection.Zabbix, kind)
			require.Equal(t, "prod", name)

			calls++

			return connection.Entry{
				Config: Config{URL: srv.URL, Token: token},
			}, nil
		},
	)
	c := NewWithProvider(p, slog.Default())

	_, err := c.Fetch(t.Context(), "prod", `{"method":"host.get"}`, nil)
	require.ErrorContains(t, err, "receiver showed ***")
	require.NotContains(t, err.Error(), token[:1])
	require.Equal(t, 1, calls)
}

// TestRejectedWithoutRequest проверяет отказ для запрещённого метода до отправки запроса.
func TestRejectedWithoutRequest(t *testing.T) {
	c, calls := newTestCollector(t, reply("[]"))

	_, err := fetch(c, `{"method":"host.delete","params":["10084"]}`, nil)
	require.ErrorContains(t, err, "host.delete")

	// Zabbix берёт только первые два сегмента: host.delete.get выполнил бы host.delete.
	for _, m := range []string{"host.delete.get", ".get", "host..get", "HOST.GET"} {
		_, err = fetch(c, `{"method":"`+m+`","params":{}}`, nil)
		require.ErrorContains(t, err, "forbidden", m)
	}

	_, err = fetch(c, `{"method":"host.get","params":{},"extra":1}`, nil)
	require.Error(t, err)

	_, err = fetch(c, `{"method":"host.get"} {"x":1}`, nil)
	require.Error(t, err)

	_, err = fetch(c, `{"params":{}}`, nil)
	require.Error(t, err)

	require.Zero(t, calls.Load())
}

// TestSubstitution проверяет подстановку именованных параметров в JSON-запрос.
func TestSubstitution(t *testing.T) {
	var got map[string]any

	c, _ := newTestCollector(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(b, &got))
		reply("[]")(w, r)
	})

	_, err := fetch(
		c,
		`{"method":"host.get","params":{"groupids":["${group}"]}}`,
		map[string]string{"group": "15"},
	)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"groupids": []any{"15"}}, got["params"])

	_, err = fetch(
		c,
		`{"method":"host.get","params":{"search":{"name":"${q}"}}}`,
		map[string]string{"q": `a", "x": "1`},
	)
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
	c, calls := newTestCollector(t, reply("[]"))

	_, err := fetch(c, `{"method":"host.get","params":{"host":"${host}"}}`, nil)
	require.ErrorContains(t, err, "host")
	require.Zero(t, calls.Load())
}

// TestNumberLiteralKept проверяет сохранение числовых литералов JSON-запроса.
func TestNumberLiteralKept(t *testing.T) {
	c, _ := newTestCollector(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(b), `"time_from":1729700000`)
		reply("[]")(w, r)
	})

	_, err := fetch(
		c,
		`{"method":"problem.get","params":{"time_from":1729700000}}`,
		nil,
	)
	require.NoError(t, err)
}

// TestFlattenNested проверяет разворачивание вложенных объектов ответа.
func TestFlattenNested(t *testing.T) {
	c, _ := newTestCollector(t, reply(
		`[{"eventid":"1","severity":"4","hosts":[{"host":"db1"}],"tags":[{"tag":"svc","value":"api"}]}]`,
	))

	rows, err := fetch(c, `{"method":"problem.get","params":{}}`, nil)
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{
		"eventid": "1", "severity": "4", "hosts.0.host": "db1",
		"tags.0.tag": "svc", "tags.0.value": "api",
	}}, rows)
}

// TestScalarObjectEmptyAndNumber проверяет преобразование скаляров, объектов и пустых результатов.
func TestScalarObjectEmptyAndNumber(t *testing.T) {
	q := `{"method":"host.get","params":{}}`

	c, _ := newTestCollector(t, reply(`"42"`))
	rows, err := fetch(c, q, nil)
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{"result": "42"}}, rows)

	c, _ = newTestCollector(t, reply(`{"a":{"b":"c"}}`))
	rows, err = fetch(c, q, nil)
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{"a.b": "c"}}, rows)

	c, _ = newTestCollector(t, reply(`[]`))
	rows, err = fetch(c, q, nil)
	require.NoError(t, err)
	require.Empty(t, rows)

	c, _ = newTestCollector(t, reply(`[{"n":5}]`))
	rows, err = fetch(c, q, nil)
	require.NoError(t, err)
	require.InEpsilon(t, 5.0, rows[0]["n"], 1e-9)
}

// TestRPCError проверяет передачу ошибки Zabbix API.
func TestRPCError(t *testing.T) {
	c, _ := newTestCollector(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(
				`{"jsonrpc":"2.0","error":{"code":-32602,"message":"Invalid params.",` +
					`"data":"Invalid parameter \"/\": unexpected parameter \"foo\"."},"id":1}`,
			),
		)
	})

	_, err := fetch(c, `{"method":"problem.get","params":{"foo":1}}`, nil)
	require.ErrorContains(t, err, "Invalid params.")
	require.ErrorContains(t, err, "unexpected parameter")
	require.NotContains(t, err.Error(), "secret")
}

// TestHTTP502 проверяет обработку ошибки HTTP-сервера.
func TestHTTP502(t *testing.T) {
	c, _ := newTestCollector(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)

		_, _ = w.Write([]byte("<html>Bad Gateway</html>"))
	})

	_, err := fetch(c, `{"method":"host.get","params":{}}`, nil)
	require.ErrorContains(t, err, "502")
}

// TestUnknownSource проверяет отказ для неизвестного источника.
func TestUnknownSource(t *testing.T) {
	c, _ := newTestCollector(t, reply("[]"))

	_, err := c.Fetch(
		context.Background(),
		"nope",
		`{"method":"host.get"}`,
		nil,
	)
	require.ErrorContains(t, err, "nope")
}

// TestNewValidation проверяет обязательность адреса и токена источника.
func TestNewValidation(t *testing.T) {
	_, err := New(map[string]Config{"prod": {Token: "t"}}, slog.Default())
	require.ErrorContains(t, err, `zabbix "prod": url is not set`)

	_, err = New(map[string]Config{"prod": {URL: "http://x"}}, slog.Default())
	require.ErrorContains(t, err, `zabbix "prod": token is not set`)
}

func TestFetchSourceSnapshot(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			assert.Equal(
				t,
				"Bearer snapshot-token",
				r.Header.Get("Authorization"),
			)

			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":[
			{"z":{"b":1,"a":null},"l":[{"d":true,"c":2}]},
			{"z":{"f":"value"},"a":9007199254740993}]}`)
		}),
	)

	defer server.Close()

	c := NewWithProvider(nil, slog.New(slog.DiscardHandler))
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
