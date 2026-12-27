package lua

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"
)

// CompileError содержит диагностику парсера или компилятора Lua.
type CompileError struct {
	// Line — номер строки исходного текста, начиная с 1.
	Line int
	// Message — текст диагностики.
	Message string
}

func (e *CompileError) Error() string {
	return fmt.Sprintf("Lua line %d: %s", e.Line, e.Message)
}

// Compile проверяет исходный текст Lua без создания VM и запуска кода.
func Compile(source string) error {
	return compile(source, false)
}

// ErrEmptyScript означает, что в скрипте нет ни одной инструкции Lua.
var ErrEmptyScript = errors.New("empty Lua script")

// CompileLibraryScript проверяет код перед записью в библиотеку без исполнения.
func CompileLibraryScript(source string) error {
	return compile(source, true)
}

func compile(source string, requireStatement bool) error {
	const name = "script"

	chunk, err := parse.Parse(strings.NewReader(source), name)
	if syntax, ok := errors.AsType[*parse.Error](err); ok {
		// В gopher-lua 1.1.2 поле Token содержит фрагмент исходника.
		if syntax.Pos.Line == parse.EOF {
			// Парсер теряет номер строки в конце ввода.
			lastLine := strings.TrimRightFunc(source, unicode.IsSpace)
			lines := strings.NewReplacer("\r\n", "\n", "\n\r", "\n", "\r", "\n").
				Replace(lastLine)

			return &CompileError{
				Line:    strings.Count(lines, "\n") + 1,
				Message: "at EOF: " + syntax.Message,
			}
		}

		return &CompileError{
			Line:    syntax.Pos.Line,
			Message: syntax.Message,
		}
	}

	if err != nil {
		return &CompileError{Line: 1, Message: "syntax error"}
	}

	if requireStatement && len(chunk) == 0 {
		return ErrEmptyScript
	}

	_, err = lua.Compile(chunk, name)
	if compile, ok := errors.AsType[*lua.CompileError](err); ok {
		line := max(compile.Line, 1)
		// gopher-lua 1.1.2 указывает конец блока в Line, а строку goto — в сообщении.
		if _, number, found := strings.Cut(
			compile.Message,
			" for <goto> at line ",
		); found {
			if n, parseErr := strconv.Atoi(number); parseErr == nil && n > 0 {
				line = n
			}
		}

		return &CompileError{
			Line:    line,
			Message: safeCompileMessage(compile.Message),
		}
	}

	if err != nil {
		return &CompileError{Line: 1, Message: "compilation failed"}
	}

	return nil
}

func safeCompileMessage(message string) string {
	// gopher-lua 1.1.2 подставляет имена из исходника в три диагностики переходов.
	switch {
	case strings.HasPrefix(message, "no visible label "):
		return "no visible label for goto"
	case strings.HasPrefix(message, "label '"):
		return "label already defined"
	case strings.HasPrefix(message, "<goto "):
		return "goto jumps into the scope of a local variable"
	}

	switch message {
	case "too many constants", "too many local variables", "no loop to break",
		"cannot use '...' outside a vararg function", "register overflow",
		"too long to jump.", "register overflow(too many local variables)":
		return message
	default:
		return "compilation failed"
	}
}
