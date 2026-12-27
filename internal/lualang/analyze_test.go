package lualang

import (
	"strings"
	"testing"

	"prism/internal/processor/lua"

	"github.com/stretchr/testify/require"
	glua "github.com/yuin/gopher-lua"
)

func TestDiagnostics(t *testing.T) {
	t.Parallel()

	result, err := Analyze("while true do end", nil, false)
	require.NoError(t, err)
	require.Nil(t, result.Diagnostic)
	require.NotNil(t, result.Items)

	result, err = Analyze("local x = 1\nlocal 'private_label'", nil, true)
	require.NoError(t, err)
	require.Nil(t, result.Formatted)
	require.NotNil(t, result.Diagnostic)
	require.Equal(t, 2, result.Diagnostic.Line)
	require.Equal(t, "Ошибка синтаксиса.", result.Diagnostic.Message)
	require.NotContains(t, result.Diagnostic.Message, "private_label")

	result, err = Analyze("goto private_label", nil, false)
	require.NoError(t, err)
	require.NotNil(t, result.Diagnostic)
	require.Equal(t, 1, result.Diagnostic.Line)
	require.NotContains(t, result.Diagnostic.Message, "private_label")
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	code := "-- Я😀\nstring.upXX()"
	cursor := 16
	result, err := Analyze(code, &cursor, false)
	require.NoError(t, err)
	require.Equal(t, 14, result.From)
	require.Equal(t, 18, result.To)
	require.Equal(t, []Item{{Label: "upper", Insert: "upper"}}, result.Items)

	pos := len("sel")

	result, err = Analyze("sel", &pos, false)
	require.NoError(t, err)
	require.Equal(t, []Item{{Label: "select", Insert: "select"}}, result.Items)

	pos = len("math.ab")

	result, err = Analyze("math.ab", &pos, false)
	require.NoError(t, err)
	require.Equal(t, []Item{{Label: "abs", Insert: "abs"}}, result.Items)

	for _, source := range []string{"return {}", "f()", "return ", "if inputs then", "return 42\n"} {
		cursor := len(source)

		result, err = Analyze(source+"value", &cursor, false)
		require.NoError(t, err)
		require.Empty(t, result.Items, source)
		require.Equal(t, cursor, result.To)
	}

	for _, pos := range []int{-1, 5, 21} {
		_, err = Analyze(code, &pos, false)
		require.Error(t, err)
	}

	for _, source := range []string{"-- math.ab", "--[=[\nmath.ab", "return [==[math.ab", `"x\"math.ab`, "io.", "os.exe", "x.math.ab", "debug."} {
		pos := len(source)

		result, err = Analyze(source, &pos, false)
		require.NoError(t, err)
		require.Empty(t, result.Items, source)
	}
}

func TestSandbox(t *testing.T) {
	t.Parallel()

	runtime, err := lua.NewLuaRuntime(nil)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)

	vm := runtime.GetVM()
	for _, scope := range []string{"", "string", "math", "table", "os"} {
		source := ""
		if scope != "" {
			source = scope + "."
		}

		pos := len(source)
		result, err := Analyze(source, &pos, false)
		require.NoError(t, err)
		require.NotEmpty(t, result.Items)

		for _, item := range result.Items {
			if scope == "" {
				if item.Label == "inputs" || item.Label == "params" {
					continue
				}

				require.NotContains(
					t,
					[]string{"print", "_printregs"},
					item.Label,
				)
				require.NotEqual(
					t,
					glua.LNil,
					vm.GetGlobal(item.Label),
					item.Label,
				)
			} else {
				require.NotEqual(
					t,
					glua.LNil,
					vm.GetField(vm.GetGlobal(scope), item.Label),
					item.Label,
				)
			}
		}

		if scope == "" {
			for _, name := range []string{"inputs", "params", "ipairs"} {
				require.Contains(
					t,
					result.Items,
					Item{Label: name, Insert: name},
				)
			}
		}
	}
}

func TestFormat(t *testing.T) {
	t.Parallel()

	source := "if x then\n-- end\nif y then\nreturn [=[\n  then\n]=]\nelseif z then\n--[==[\nend\n]==]\nreturn 'a\\\n b'\nelse\nreturn {}\nend\nend\n"
	want := "if x then\n  -- end\n  if y then\n    return [=[\n  then\n]=]\n  elseif z then\n    --[==[\nend\n]==]\n    return 'a\\\n b'\n  else\n    return {}\n  end\nend\n"

	for _, code := range []string{source, want} {
		result, err := Analyze(code, nil, true)
		require.NoError(t, err)
		require.Nil(t, result.Diagnostic)
		require.NotNil(t, result.Formatted)
		require.Equal(t, want, *result.Formatted)
	}

	nested := "function f()\r\nrepeat\r\nlocal x = {\r\n1\r\n}\r\nuntil true\r\nend"
	require.Equal(
		t,
		"function f()\r\n  repeat\r\n    local x = {\r\n      1\r\n    }\r\n  until true\r\nend",
		indent(nested),
	)

	deep := strings.Repeat("do\n", 500) + strings.Repeat("end\n", 500)
	require.Less(t, len(indent(deep)), 200000)
}
