package lua

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompileReportsLineAndMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  string
		line    int
		message string
	}{
		{"syntax", "local x = 1\nlocal = 2", 2, "syntax error"},
		{
			"eof",
			strings.Repeat("-- comment\r\n", 6) + "function f()\n \n",
			7,
			"at EOF",
		},
		{"compilation", "local x = 1\nbreak", 2, "break"},
		{
			"missing_label_first",
			"goto missing\nreturn 1",
			1,
			"no visible label for goto",
		},
		{
			"missing_label_second",
			"local x = 1\ngoto missing",
			2,
			"no visible label for goto",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var issue *CompileError

			require.ErrorAs(t, Compile(tt.source), &issue)
			require.Equal(t, tt.line, issue.Line)
			require.Contains(t, issue.Message, tt.message)
		})
	}
}

func TestCompileDoesNotExecute(t *testing.T) {
	t.Parallel()

	require.NoError(t, Compile("os.exit(42)"))
}

func TestCompileDiagnosticsOmitSource(t *testing.T) {
	t.Parallel()

	const marker = "PrivateMarker"

	tests := []struct{ name, source, reason string }{
		{"lexer", "local value = '" + marker + "\n", "unterminated string"},
		{"parser", "local '" + marker + "'", "syntax error"},
		{"missing_label", "goto " + marker, "no visible label"},
		{
			"duplicate_label",
			"::" + marker + "::\n::" + marker + "::",
			"label already defined",
		},
		{
			"jump_into_scope",
			"goto target\nlocal " + marker + " = 1\n::target::\nreturn " + marker,
			"goto jumps into the scope of a local variable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var issue *CompileError

			require.ErrorAs(t, Compile(tt.source), &issue)
			require.Positive(t, issue.Line)
			require.Contains(t, issue.Message, tt.reason)
			require.NotContains(t, issue.Error(), marker)
		})
	}
}

func TestCompileLibraryScript(t *testing.T) {
	t.Parallel()

	for _, source := range []string{"", " \t\r\n", "-- строка\n--[=[\nreturn 1\n]=]"} {
		require.NoError(t, Compile(source))
		require.ErrorIs(t, CompileLibraryScript(source), ErrEmptyScript)
	}

	require.NoError(t, CompileLibraryScript("os.exit(42)"))
	require.NoError(t, CompileLibraryScript("return '--[[]]'"))

	var syntax *CompileError

	require.ErrorAs(t, CompileLibraryScript("--[=[ incomplete"), &syntax)
}
