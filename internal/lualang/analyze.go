// Package lualang проверяет и форматирует текст Lua без запуска пользовательского кода.
package lualang

import (
	"errors"
	"strings"
	"unicode/utf16"

	"prism/internal/processor/lua"

	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// Result задаёт замену [From, To) в единицах UTF-16.
type Result struct {
	From       int         `json:"from"`
	To         int         `json:"to"`
	Items      []Item      `json:"items"`
	Diagnostic *Diagnostic `json:"diagnostic,omitempty"`
	Formatted  *string     `json:"formatted,omitempty"`
}

// Item содержит подпись и вставляемое имя.
type Item struct {
	Label  string `json:"label"`
	Insert string `json:"insert"`
}

// Diagnostic содержит безопасную ошибку компиляции со строкой от единицы.
type Diagnostic struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// Analyze проверяет документ, при наличии курсора дополняет имя, по команде выравнивает отступы.
func Analyze(code string, cursor *int, format bool) (Result, error) {
	result := Result{Items: []Item{}}
	if cursor != nil {
		pos, ok := byteOffset(code, *cursor)
		if !ok {
			return result, errors.New("invalid UTF-16 cursor")
		}

		result.From, result.To = *cursor, *cursor
		result.complete(code, pos)
	}

	if err := lua.Compile(code); err != nil {
		diagnostic := Diagnostic{
			Line:    1,
			Message: "Не удалось скомпилировать код Lua.",
		}
		if e, ok := errors.AsType[*lua.CompileError](err); ok {
			switch strings.TrimPrefix(e.Message, "at EOF: ") {
			case "syntax error":
				diagnostic.Message = "Ошибка синтаксиса."
				if strings.HasPrefix(e.Message, "at EOF: ") {
					diagnostic.Message = "Неожиданный конец кода. Проверьте скобки и закрывающие end."
				}

			case "unterminated string":
				diagnostic.Message = "Не закрыта строка."
			case "no loop to break":
				diagnostic.Message = "Оператор break допустим только внутри цикла."
			case "no visible label for goto":
				diagnostic.Message = "Метка для перехода goto недоступна."
			}

			diagnostic.Line = e.Line
		}

		result.Diagnostic = &diagnostic
	} else if format {
		formatted := indent(code)

		result.Formatted = &formatted
	}

	return result, nil
}

func byteOffset(code string, cursor int) (int, bool) {
	for pos, r := range code {
		if cursor <= 0 {
			return pos, cursor == 0
		}

		cursor -= utf16.RuneLen(r)
	}

	return len(code), cursor == 0
}

var names = map[string]string{
	"":       "assert error getmetatable inputs ipairs math next os pairs params pcall rawequal rawget rawset require select setmetatable string table tonumber tostring type unpack xpcall",
	"string": "byte char find format gmatch gsub len lower match rep reverse sub upper",
	"table":  "concat getn insert maxn remove sort",
	"math":   "abs acos asin atan atan2 ceil cos cosh deg exp floor fmod frexp huge ldexp log log10 max min mod modf pi pow rad random randomseed sin sinh sqrt tan tanh",
	"os":     "clock date difftime time",
}

func (r *Result) complete(code string, pos int) {
	// Суффикс превращает даже пустое имя в идентификатор. В комментарии или строке сканер его не вернёт.
	sc := parse.NewScanner(strings.NewReader(code[:pos]+"_"), "")

	var (
		lexer               parse.Lexer
		before, owner, prev ast.Token
	)

	for {
		tok, err := sc.Scan(&lexer)
		if err != nil || tok.Type == parse.EOF {
			return
		}

		if sc.Peek() != parse.EOF {
			before, owner, prev = owner, prev, tok

			continue
		}

		if tok.Type != parse.TIdent {
			return
		}

		scope := ""
		if prev.Type == '.' || prev.Type == ':' {
			if owner.Type != parse.TIdent || before.Type == '.' ||
				before.Type == ':' {
				return
			}

			scope = owner.Str
		}

		prefix := strings.TrimSuffix(tok.Str, "_")
		if scope == "" && prefix == "" && code != "" {
			return
		}

		end := pos

		for end < len(code) && isNameByte(code[end]) {
			end++
		}

		for name := range strings.FieldsSeq(names[scope]) {
			if strings.HasPrefix(name, prefix) &&
				name != code[pos-len(prefix):end] {
				r.Items = append(r.Items, Item{Label: name, Insert: name})
			}
		}

		if len(r.Items) > 0 {
			r.From -= len(prefix)

			r.To += end - pos
		}

		return
	}
}

func isNameByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' ||
		b >= '0' && b <= '9'
}
