package grafana

import (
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

// Тестовые ответы задают набор правил Grafana с разными состояниями оповещений.
const (
	// rulesBody — пример ответа Grafana с группами правил и активными оповещениями.
	rulesBody = `{"status":"success","data":{"groups":[
{"name":"g1","file":"folderA","rules":[
 {"name":"HighCPU","state":"firing","health":"ok","lastEvaluation":"2026-10-23T10:00:00Z","labels":{"team":"ops"},
  "alerts":[
   {"labels":{"alertname":"HighCPU","host":"a"},"annotations":{"summary":"hot"},"state":"Alerting","activeAt":"2026-10-23T09:00:00Z","value":"[ var='B' value=1 ]"},
   {"labels":{"host":"b","state":"x"},"annotations":{},"state":"Pending","activeAt":"2026-10-23T09:30:00Z","value":"v2"}]},
 {"name":"Idle","state":"inactive","health":"ok","lastEvaluation":"0001-01-01T00:00:00Z","labels":{},
  "alerts":[{"labels":{"host":"n"},"annotations":{},"state":"Normal (MissingSeries)","activeAt":"2026-10-23T09:00:00Z","value":""}]}]},
{"name":"g2","file":"folderB","rules":[
 {"name":"Disk","state":"pending","health":"ok","lastEvaluation":"2026-10-23T10:00:00Z","labels":{},
  "alerts":[{"labels":{"host":"c"},"annotations":{},"state":"Pending","activeAt":"0001-01-01T00:00:00Z","value":"v3"}]}]}]}}`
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
			Kind: connection.Grafana, Name: "g",
			Config: connection.GrafanaConfig{
				URL: srv.URL + "/", Token: "secret", Timeout: 5 * time.Second,
			},
		},
	}, &calls
}

// rulesHandler возвращает тестовый JSON со сгруппированными правилами.
func rulesHandler(
	w http.ResponseWriter,
	_ *http.Request,
) {
	_, _ = w.Write([]byte(rulesBody))
}

// TestPathAndBearer проверяет путь запроса и Bearer-токен.
func TestPathAndBearer(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/prometheus/grafana/api/v1/rules", r.URL.Path)
		assert.Equal(t, "Bearer secret", r.Header.Get(httplib.Authorization))
		assert.Equal(t, "application/json", r.Header.Get(httplib.Accept))
		rulesHandler(w, r)
	})

	req.Query = "rules"

	_, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
}

func TestFetchSourceRedactsSnapshotToken(t *testing.T) {
	const token = "Qz!"

	var calls atomic.Int32

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/prometheus/grafana/api/v1/rules", r.URL.Path)
			calls.Add(1)
			assert.Equal(
				t,
				"Bearer "+token,
				r.Header.Get(httplib.Authorization),
			)
			w.WriteHeader(http.StatusBadRequest)

			prefix := "receiver showed " + token + " "
			body := prefix + strings.Repeat(".", 198-len(prefix)) + token

			_, _ = w.Write([]byte(body))
		}),
	)
	defer srv.Close()

	_, err := New(
		slog.Default(),
	).FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Grafana, Name: "ops",
			Config: connection.GrafanaConfig{URL: srv.URL, Token: token},
		},
		Query: "rules",
	})
	require.ErrorContains(t, err, "receiver showed ***")
	require.NotContains(t, err.Error(), token[:2])
	require.EqualValues(t, 1, calls.Load())
}

// TestRules проверяет преобразование правил Grafana в строки отчёта.
func TestRules(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, rulesHandler)

	req.Query = "rules"

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	eval := time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC)

	require.Equal(t, "team", got.Columns[7].Name)
	require.Equal(t, [][]any{
		{"folderA", "g1", "HighCPU", "firing", "ok", eval, int64(2), "ops"},
		{"folderA", "g1", "Idle", "inactive", "ok", nil, int64(0), nil},
		{"folderB", "g2", "Disk", "pending", "ok", eval, int64(1), nil},
	}, got.Rows)
}

// TestActive проверяет выбор активных оповещений.
func TestActive(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, rulesHandler)

	req.Query = "active"

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	at := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)

	require.Equal(t, []table.Column{
		{Name: "host", Type: table.String},
		{Name: "annotation_summary", Type: table.String},
	}, got.Columns[6:])
	// Служебная колонка state перезаписывает одноимённую метку.
	require.Equal(t, [][]any{
		{
			"HighCPU",
			"Alerting",
			at,
			"[ var='B' value=1 ]",
			"folderA",
			"g1",
			"a",
			"hot",
		},
		{
			"HighCPU",
			"Pending",
			at.Add(30 * time.Minute),
			"v2",
			"folderA",
			"g1",
			"b",
			nil,
		},
		{"Disk", "Pending", nil, "v3", "folderB", "g2", "c", nil},
	}, got.Rows)
}

// TestFilters проверяет фильтрацию правил по папке, группе и состоянию.
func TestFilters(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, rulesHandler)

	req.Query = "active"
	req.Params = map[string]string{"state": "Pending", "folder": "folderB"}

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	require.Equal(t, "Disk", got.Rows[0][0])

	req.Query = "rules"
	req.Params = map[string]string{"alertname": "Idle"}
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	require.Equal(t, "Idle", got.Rows[0][2])

	req.Params = map[string]string{"group": "g2"}
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	require.Equal(t, "Disk", got.Rows[0][2])
}

// TestValidationBeforeRequest проверяет отклонение неверных параметров до HTTP-запроса.
func TestValidationBeforeRequest(t *testing.T) {
	c := New(slog.Default())
	req, calls := newTestSource(t, rulesHandler)

	req.Query = "rules"
	req.Params = map[string]string{"limit": "5"}

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "limit")

	req.Query = "history"
	req.Params = map[string]string{"folder": "x"}
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "folder")

	req.Query = "nope"
	req.Params = nil
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "active, rules, history")

	require.Zero(t, calls.Load())
}

// TestHistory проверяет преобразование истории оповещений.
func TestHistory(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/annotations", r.URL.Path)

		q := r.URL.Query()
		assert.Equal(t, "alert", q.Get("type"))
		assert.Equal(t, "1792749600000", q.Get("from"))
		assert.Equal(t, "1792753200000", q.Get("to"))
		assert.Equal(t, "10000", q.Get("limit"))

		_, _ = w.Write([]byte(`[
{"time":1792749600000,"timeEnd":0,"alertName":"A","prevState":"Normal","newState":"Alerting","text":"t1"},
{"time":1792749700000,"timeEnd":1792749800000,"alertName":"","prevState":"Alerting","newState":"Normal","text":"B {alertname=B, team=x} - "}]`))
	})

	req.Query = "history"
	req.Params = map[string]string{
		"from": "2026-10-23T10:00:00Z",
		"to":   "1792753200000",
	}

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)

	// Во втором событии имя оповещения присутствует только в тексте.
	at := time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC)
	require.Equal(t, [][]any{
		{at, nil, "A", "Normal", "Alerting", "t1"},
		{
			at.Add(100 * time.Second),
			at.Add(200 * time.Second),
			"B",
			"Alerting",
			"Normal",
			"B {alertname=B, team=x} - ",
		},
	}, got.Rows)

	req.Params["alertname"] = "B"
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	require.Equal(t, "B", got.Rows[0][2])
}

// TestHistoryBadParams проверяет неверные границы и ограничения истории.
func TestHistoryBadParams(t *testing.T) {
	c := New(slog.Default())
	req, calls := newTestSource(t, rulesHandler)

	req.Query = "history"
	req.Params = map[string]string{"from": "вчера"}

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "from")

	req.Params = map[string]string{"limit": "0"}
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "limit")

	require.Zero(t, calls.Load())
}

// TestHTTPError проверяет обработку неуспешного HTTP-ответа.
func TestHTTPError(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)

		_, _ = w.Write([]byte(`{"message":"access denied"}`))
	})

	for _, mode := range []string{"rules", "history"} {
		req.Query = mode

		_, err := c.FetchSource(t.Context(), req)
		require.ErrorContains(t, err, "403")
		require.ErrorContains(t, err, "access denied")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestResponseShape(t *testing.T) {
	t.Parallel()

	c := New(slog.Default())
	for _, tc := range []struct {
		mode  string
		code  int
		body  string
		valid bool
	}{
		{"history", 200, "null", false},
		{"history", 200, "[]", true},
		{"rules", 200, `{"status":"success","data":{}}`, false},
		{"rules", 200, `{"status":"success","data":{"groups":[]}}`, true},
		{"rules", 403, `{"status":"success","data":{"groups":[]}}`, false},
	} {
		req, _ := newTestSource(
			t,
			func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.code)

				_, _ = w.Write([]byte(tc.body))
			},
		)

		req.Query = tc.mode

		data, err := c.FetchSource(t.Context(), req)

		if tc.valid {
			require.NoError(t, err)
			require.Empty(t, data.Rows)
		} else {
			require.Error(t, err, tc.body)
		}
	}
}

// TestStatusError проверяет ошибку, возвращённую Grafana API.
func TestStatusError(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(
			[]byte(`{"status":"error","errorType":"bad_data","error":"boom"}`),
		)
	})

	req.Query = "rules"

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "bad_data: boom")

	req, _ = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	})

	req.Query = "rules"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "not a rules API")
}

// TestErrorsKeepCodeAndBody проверяет сохранение кода и тела ответа в тексте ошибки.
func TestErrorsKeepCodeAndBody(t *testing.T) {
	c := New(slog.Default())
	req, _ := newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)

		_, _ = w.Write(
			[]byte(`{"status":"error","errorType":"bad_data","error":"boom"}`),
		)
	})

	req.Query = "rules"

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "502")
	require.ErrorContains(t, err, "bad_data: boom")
	require.ErrorContains(t, err, `"status":"error"`)

	req, _ = newTestSource(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html>oops</html>`))
	})

	req.Query = "history"
	_, err = c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "200")
	require.ErrorContains(t, err, "<html>oops</html>")
}

// TestUnknownGrafana проверяет отказ для неизвестного сервера Grafana.
func TestUnknownGrafana(t *testing.T) {
	_, err := New(
		slog.Default(),
	).FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{Kind: connection.Grafana, Name: "zzz"},
		Query:      "rules",
	})
	require.ErrorContains(t, err, `grafana connection "zzz" is unavailable`)
}

func TestFetchSourceModes(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(
				t,
				"Bearer snapshot-token",
				r.Header.Get(httplib.Authorization),
			)

			if r.URL.Path == "/api/annotations" {
				assert.Equal(t, "10000", r.URL.Query().Get("limit"))

				_, _ = io.WriteString(
					w,
					`[{"time":1000,"text":"label {state}"}]`,
				)

				return
			}

			_, _ = io.WriteString(
				w,
				`{"status":"success","data":{"groups":[{"name":"g","file":"f","rules":[
			{"name":"r","labels":{"z":"1","a":"2"},"alerts":[
				{"state":"Normal","labels":{"ignored":"1"}},
				{"state":"Alerting","labels":{"y":"3","b":"4"},"annotations":{"c":"5","a":"6"}}]}
		]}]}}`,
			)
		}),
	)
	defer server.Close()

	c := New(slog.New(slog.DiscardHandler))
	req := collector.SourceRequest{Connection: connection.Entry{
		Kind: connection.Grafana,
		Name: "dash",
		Config: connection.GrafanaConfig{
			URL:   server.URL,
			Token: "snapshot-token",
		},
	}}

	req.Query = "rules"

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "folder", Type: table.String},
		{Name: "group", Type: table.String},
		{Name: "rule", Type: table.String},
		{Name: "state", Type: table.String},
		{Name: "health", Type: table.String},
		{Name: "last_evaluation", Type: table.DateTime},
		{Name: "active_instances", Type: table.Integer},
		{Name: "z", Type: table.String},
		{Name: "a", Type: table.String},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{{"f", "g", "r", "", "", nil, int64(1), "1", "2"}},
		got.Rows,
	)

	req.Query = "active"
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "alertname", Type: table.String},
		{Name: "state", Type: table.String},
		{Name: "active_at", Type: table.DateTime},
		{Name: "value", Type: table.String},
		{Name: "folder", Type: table.String},
		{Name: "group", Type: table.String},
		{Name: "y", Type: table.String},
		{Name: "b", Type: table.String},
		{Name: "annotation_c", Type: table.String},
		{Name: "annotation_a", Type: table.String},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{{"r", "Alerting", nil, "", "f", "g", "3", "4", "5", "6"}},
		got.Rows,
	)

	req.Query = "history"
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(
		t,
		table.Column{Name: "time", Type: table.DateTime},
		got.Columns[0],
	)
	require.Equal(
		t,
		[][]any{{time.Unix(1, 0).UTC(), nil, "label", "", "", "label {state}"}},
		got.Rows,
	)
}
