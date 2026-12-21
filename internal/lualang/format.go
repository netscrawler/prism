package lualang

import (
	"strings"

	"github.com/yuin/gopher-lua/parse"
)

func indent(code string) string {
	sc := parse.NewScanner(strings.NewReader(code), "")

	var (
		lexer parse.Lexer
		out   strings.Builder
	)

	depth, line, start, last := 0, 1, 0, 0

	for {
		for sc.Peek() == ' ' || sc.Peek() == '\t' || sc.Peek() == '\r' || sc.Peek() == '\n' {
			sc.Next()
		}

		if sc.Peek() == parse.EOF {
			break
		}

		for line < sc.Pos.Line {
			start += strings.IndexAny(code[start:], "\r\n") + 1
			if start < len(code) &&
				(code[start-1] == '\r' && code[start] == '\n' || code[start-1] == '\n' && code[start] == '\r') {
				start++
			}

			line++
		}

		offset := start + sc.Pos.Column
		kind := nextKind(sc, &lexer, code[offset:])

		switch kind {
		case parse.EOF:
			return code
		case parse.TEnd, parse.TUntil, parse.TElse, parse.TElseIf, '}':
			depth--
		}

		if start >= last && strings.Trim(code[start:offset], " \t") == "" {
			out.WriteString(code[last:start])
			// Ограничиваем рост ответа при глубокой вложенности.
			out.WriteString(strings.Repeat("  ", min(depth, 32)))

			last = offset
		}

		switch kind {
		case parse.TThen,
			parse.TDo,
			parse.TRepeat,
			parse.TFunction,
			parse.TElse,
			'{':
			depth++
		}
	}

	out.WriteString(code[last:])

	return out.String()
}

// Сканер пропускает комментарии. Отделяем их, чтобы сохранить внутренние строки и выровнять начало.
func nextKind(sc *parse.Scanner, lexer *parse.Lexer, rest string) int {
	if strings.HasPrefix(rest, "--") {
		sc.Next()
		sc.Next()

		if !strings.HasPrefix(rest, "--[[") &&
			!strings.HasPrefix(rest, "--[=") {
			for sc.Peek() != parse.EOF && sc.Peek() != '\n' && sc.Peek() != '\r' {
				sc.Next()
			}

			return 0
		}
	}

	tok, err := sc.Scan(lexer)
	if err != nil {
		return parse.EOF
	}

	return tok.Type
}
