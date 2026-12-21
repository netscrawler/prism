package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"prism/internal/connection"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// ErrCursor означает позицию за пределами SQL или внутри суррогатной пары.
var ErrCursor = errors.New("invalid UTF-16 cursor")

// Completion описывает замену диапазона [From, To) в единицах UTF-16.
type Completion struct {
	From  int              `json:"from"`
	To    int              `json:"to"`
	Items []CompletionItem `json:"items"`
}

// CompletionItem разделяет видимое имя и его запись в SQL.
type CompletionItem struct {
	Label  string `json:"label"`
	Insert string `json:"insert"`
}

type completionContext struct {
	prefix, schema, table string
	relations             bool
}

// Complete разбирает документ локально. В БД уходят только параметры запросов каталога.
func Complete(
	ctx context.Context,
	entry connection.Entry,
	query string,
	cursor int,
) (Completion, error) {
	result := Completion{From: cursor, To: cursor, Items: []CompletionItem{}}
	pos := 0

	for _, r := range query {
		if cursor <= 0 {
			break
		}

		cursor -= utf16.RuneLen(r)

		pos += utf8.RuneLen(r)
	}

	if cursor != 0 || pos > len(query) {
		return result, ErrCursor
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}

	scope, start, end := scanCompletion(query, pos)
	switch {
	case scope.relations || scope.table != "":
		items, err := scope.catalog(ctx, entry)
		if err != nil {
			return result, err
		}

		result.Items = items

	case scope.prefix != "":
		for word := range strings.FieldsSeq("SELECT FROM WHERE JOIN LEFT RIGHT INNER OUTER ON AS GROUP BY ORDER LIMIT OFFSET HAVING DISTINCT WITH UNION ALL AND OR NOT NULL CASE WHEN THEN ELSE END ASC DESC") {
			if strings.HasPrefix(strings.ToLower(word), scope.prefix) {
				result.Items = append(
					result.Items,
					CompletionItem{Label: word, Insert: word},
				)
			}
		}
	}

	result.Items = slices.DeleteFunc(
		result.Items,
		func(item CompletionItem) bool {
			return item.Insert == query[start:end]
		},
	)
	if len(result.Items) > 0 {
		for _, r := range query[start:pos] {
			result.From -= utf16.RuneLen(r)
		}

		for _, r := range query[pos:end] {
			result.To += utf16.RuneLen(r)
		}
	}

	return result, nil
}

// scanCompletion ограничивает поиск псевдонимов текущим выражением, включая FROM справа от курсора.
func scanCompletion(sql string, pos int) (completionContext, int, int) {
	scan, err := pg.Scan(sql)
	if err != nil && pos == len(sql) && strings.Contains(sql, `"`) {
		// Замыкаем незаконченный идентификатор только для сканера.
		scan, err = pg.Scan(sql + `"`)
	}

	if err != nil {
		return completionContext{}, pos, pos
	}

	start, end := pos, pos

	var (
		prefix  string
		words   []string
		selects int
	)

	at := 0

	for _, token := range scan.GetTokens() {
		kind, keyword := token.GetToken(), token.GetKeywordKind()
		a, b := int(token.GetStart()), min(len(sql), int(token.GetEnd()))

		if kind == pg.Token_ASCII_59 {
			if a >= pos {
				break
			}

			words = nil
			selects = 0
			at = 0

			continue
		}

		if kind == pg.Token_SQL_COMMENT ||
			kind == pg.Token_C_COMMENT {
			if a < pos && pos <= b {
				return completionContext{}, pos, pos
			}

			continue
		}

		if kind == pg.Token_SELECT {
			selects++
		}

		word := sql[a:b]
		if a < pos && pos <= b {
			if kind == pg.Token_IDENT ||
				keyword != pg.KeywordKind_NO_KEYWORD {
				start, end = a, b
				prefix = identifier(sql[a:pos])

				continue
			}

			if kind != pg.Token_ASCII_46 {
				return completionContext{}, pos, pos
			}
		}

		switch {
		case kind == pg.Token_ASCII_46,
			kind == pg.Token_IDENT,
			kind == pg.Token_FROM,
			kind == pg.Token_JOIN,
			kind == pg.Token_AS,
			keyword == pg.KeywordKind_UNRESERVED_KEYWORD,
			keyword == pg.KeywordKind_COL_NAME_KEYWORD:
		default:
			word = ""
		}

		if b <= pos {
			at++
		}

		words = append(words, word)
	}

	scope := resolveCompletion(words, at)
	if selects > 1 && scope.table != "" {
		return completionContext{}, pos, pos
	}

	if scope.relations || scope.table != "" || at == 0 || words[at-1] != "." {
		scope.prefix = prefix
	}

	return scope, start, end
}

func identifier(s string) string {
	if strings.HasPrefix(s, `"`) {
		return strings.ReplaceAll(strings.TrimSuffix(s[1:], `"`), `""`, `"`)
	}

	return strings.ToLower(s)
}

func relationStart(word string) bool {
	return strings.EqualFold(word, "from") || strings.EqualFold(word, "join")
}

func resolveCompletion(words []string, at int) completionContext {
	if at > 0 && relationStart(words[at-1]) {
		return completionContext{relations: true}
	}

	if at < 2 || words[at-1] != "." {
		return completionContext{}
	}

	name := identifier(words[at-2])
	if at >= 3 && relationStart(words[at-3]) {
		return completionContext{relations: true, schema: name}
	}

	var match completionContext

	for i, word := range words {
		if !relationStart(word) || i+1 >= len(words) {
			continue
		}

		source := completionContext{table: identifier(words[i+1])}
		j := i + 2

		if j+1 < len(words) && words[j] == "." {
			source.schema, source.table = source.table, identifier(words[j+1])

			j += 2
		}

		if j < len(words) && strings.EqualFold(words[j], "as") {
			j++
		}

		alias := source.table
		if j < len(words) && words[j] != "" && !relationStart(words[j]) {
			alias = identifier(words[j])
		}

		if alias == name && source.table != "" {
			if match.table != "" {
				return completionContext{}
			}

			match = source
		}
	}

	return match
}
