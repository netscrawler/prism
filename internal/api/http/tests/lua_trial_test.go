package tests

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

const (
	luaTrialPath = luaEditorPath + "/trial"
)

func TestLuaTrial(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	id, token := f.account(t, auth.RoleEditor)
	call := func(input string, status int) string {
		t.Helper()

		rec := f.call(
			t,
			token,
			http.MethodPost,
			luaTrialPath,
			input,
			"",
			status,
		)
		validateOpenAPIResponse(t, "POST "+luaTrialPath, rec)
		require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))
		require.NotContains(t, rec.Body.String(), "private_lua")

		return rec.Body.String()
	}

	for _, n := range []int{2, 7} {
		body := fmt.Sprintf(
			`{"code":"return {out={{n=inputs.a.records[1].n*params.k}}}","inputs":{"a":[{"n":%d}]},"params":{"k":3}}`,
			n,
		)
		require.JSONEq(
			t,
			fmt.Sprintf(
				`{"outputs":{"out":{"columns":[{"name":"n","type":"integer"}],"rows":[[%d]]}}}`,
				n*3,
			),
			call(body, http.StatusOK),
		)
	}

	require.Contains(
		t,
		call(
			`{"code":"return {out={{n=params.n}}}","inputs":{},"params":{"n":9007199254740993}}`,
			http.StatusOK,
		),
		`"9007199254740993"`,
	)
	require.JSONEq(
		t,
		`{"outputs":{"a":{"columns":[],"rows":[]}}}`,
		call(`{"code":"return {a={}}","inputs":{},"params":{}}`, http.StatusOK),
	)

	const typed = `{"code":"return {a={columns={{name='i',type='integer'},{name='d',type='date'},{name='t',type='duration'}},rows={{'9007199254740993','2026-12-20','1m30s'}}}}","inputs":{},"params":{}}`

	require.Contains(
		t,
		call(typed, http.StatusOK),
		`[["9007199254740993","2026-12-20","1m30s"]]`,
	)

	require.Contains(t, call(
		`{"code":"function process() return {}, 'private_lua' end","inputs":{},"params":{}}`,
		http.StatusOK,
	), "Функция process вернула ошибку.")

	for code, reason := range map[string]string{
		`local 'private_lua'`:     "синтаксиса",
		`error('private_lua')`:    "Ошибка выполнения",
		`params.k = 2`:            "только для чтения",
		`return inputs.a.records`: "Не удалось прочитать",
	} {
		result := call(
			`{"code":"local a=1\n`+code+`","inputs":{},"params":{}}`,
			http.StatusOK,
		)
		require.Contains(t, result, `"line":2`)
		require.Contains(t, result, reason)
		require.NotContains(t, result, "stack traceback")
	}

	for _, input := range []string{
		`{}`,
		`{"code":"return {}","inputs":{"a":[null]},"params":{}}`,
		`{"code":"return {}","inputs":{"a":null},"params":{}}`,
		`{"code":"return {}","inputs":{" ":[{}]},"params":{}}`,
		`{"code":"return {}","inputs":{"a":[{"x":[]}]},"params":{}}`,
		`{"code":"return {}","inputs":{},"params":{"v":{}}}`,
	} {
		call(input, http.StatusUnprocessableEntity)
	}

	call(`{"private_lua":true}`, http.StatusBadRequest)
	call(strings.Repeat("x", 1025), http.StatusRequestEntityTooLarge)

	_, err := f.pool.Exec(
		t.Context(),
		"update accounts set role='viewer' where id=$1",
		id,
	)
	require.NoError(t, err)
	call("invalid", http.StatusForbidden)
	f.call(
		t,
		"",
		http.MethodPost,
		luaTrialPath,
		"{}",
		"",
		http.StatusUnauthorized,
	)

	var writes bool

	err = f.pool.QueryRow(t.Context(), `select exists(select from script_versions)
    or exists(select from runs) or exists(select from delivery_intents)`).
		Scan(&writes)
	require.NoError(t, err)
	require.False(t, writes)
}

func TestLuaTrialLimits(t *testing.T) {
	t.Parallel()

	handler := handlers.TrialLua(10<<20, slog.New(slog.DiscardHandler))
	call := func(ctx context.Context, body string, status int) string {
		t.Helper()

		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodPost,
			luaTrialPath,
			strings.NewReader(body),
		)
		req.Header.Set(httplib.ContentType, "application/json")

		rec := httptest.NewRecorder()
		handler(rec, req)
		require.Equal(t, status, rec.Code)

		return rec.Body.String()
	}
	call(
		t.Context(),
		strings.Repeat("x", (256<<10)+1),
		http.StatusRequestEntityTooLarge,
	)

	rows := make([]string, 100)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"k%d":1}`, i)
	}

	call(
		t.Context(),
		`{"code":"return {}","inputs":{"a":[`+strings.Join(
			rows,
			",",
		)+`]},"params":{"x":1}}`,
		http.StatusUnprocessableEntity,
	)

	const loop = `{"code":"while true do end","inputs":{},"params":{}}`

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Empty(t, call(ctx, loop, http.StatusOK))

	for body, reason := range map[string]string{
		loop: "время выполнения",
		`{"code":"return {t={{v=string.rep('x',270000)}}}","inputs":{},"params":{}}`: "256 КиБ",
		`{"code":"return {t={{v=string.rep('x',262140)}}}","inputs":{},"params":{}}`: "256 КиБ",
		`{"code":"return 1","inputs":{},"params":{}}`:                                "именованные таблицы",
	} {
		require.Contains(t, call(t.Context(), body, http.StatusOK), reason)
	}
}
