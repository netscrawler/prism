package duck_test

import (
	"context"
	"math"
	"strings"
	"testing"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.13.2 № 037.
func TestStringTransforms(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('я🌐А',42), ('  коФЕ  чАй  ',NULL), ('',3), (NULL,4)) t("t""ag",id)`)
	require.NoError(t, err)

	for _, tc := range []struct {
		name                       string
		rule                       duck.StringRule
		first, second, empty, null any
	}{
		{"suffix", duck.StringRule{Operation: "xf.concat", Suffix: " ' \n"}, "я🌐А ' \n", "  коФЕ  чАй   ' \n", " ' \n", " ' \n"},
		{"plain", duck.StringRule{Operation: "xf.concat"}, "я🌐А", "  коФЕ  чАй  ", "", ""},
		{"trimmed", duck.StringRule{Operation: "xf.trim"}, "я🌐А", "коФЕ  чАй", "", nil},
		{"upper", duck.StringRule{Operation: "xf.case"}, "Я🌐А", "  КОФЕ  ЧАЙ  ", "", nil},
		{"lower", duck.StringRule{Operation: "xf.case", Mode: "lower"}, "я🌐а", "  кофе  чай  ", "", nil},
		{"title", duck.StringRule{Operation: "xf.case", Mode: "title"}, "Я🌐а", "  Кофе  Чай  ", "", nil},
		{"chars", duck.StringRule{Operation: "xf.length"}, int64(3), int64(13), int64(0), nil},
		{"bytes", duck.StringRule{Operation: "xf.length", Unit: "bytes"}, int64(8), int64(20), int64(0), nil},
		// № 037 @D11.15.4.
		{"pad", duck.StringRule{Operation: "xf.text.padding", Length: new(4.0)}, " я🌐А", "  ко", "    ", nil},
		{"padr", duck.StringRule{Operation: "xf.text.padding", Length: new(4.0), Side: "right", Fill: "🌐'"}, "я🌐А🌐", "  ко", "🌐'🌐'", nil},
		{"padspace", duck.StringRule{Operation: "xf.text.padding", Length: new(3.0), Side: "left", Fill: "  !"}, "я🌐А", "  к", "  !", nil},
		{"whole", duck.StringRule{Operation: "xf.substring"}, "я🌐А", "  коФЕ  чАй  ", "", nil},
		{"rest", duck.StringRule{Operation: "xf.substring", Start: new(2.0)}, "🌐А", " коФЕ  чАй  ", "", nil},
		{"single", duck.StringRule{Operation: "xf.substring", Start: new(2.0), Length: new(1.0)}, "🌐", " ", "", nil},
		{"back", duck.StringRule{Operation: "xf.substring", Start: new(3.0), Length: new(-2.0)}, "я🌐", "  ", "", nil},
		{"zero", duck.StringRule{Operation: "xf.substring", Length: new(0.0)}, "", "", "", nil},
		{"outside", duck.StringRule{Operation: "xf.substring", Start: new(2147483647.0), Length: new(1.0)}, "", "", "", nil},
	} {
		tc.rule.Column = `t"ag`

		out, transformErr := s.TransformString(ctx, tc.name, "src", tc.rule)
		require.NoError(t, transformErr, tc.name)
		require.Equal(
			t,
			[][]any{
				{tc.first, int64(42)},
				{tc.second, nil},
				{tc.empty, int64(3)},
				{tc.null, int64(4)},
			},
			out.Rows,
			tc.name,
		)
	}

	rule := duck.StringRule{
		Operation:    "xf.concat",
		Column:       "id",
		OutputColumn: `a"b`,
		Suffix:       " кг",
	}
	out, err := s.TransformString(ctx, "added", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		table.Column{Name: `a"b`, Type: table.String},
		out.Columns[2],
	)
	require.Equal(t, []any{"я🌐А", int64(42), "42 кг"}, out.Rows[0])
	require.Equal(t, " кг", out.Rows[1][2])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.13.3 № 037.
func TestFormat(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT 12.5::DOUBLE AS "a""b"`)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.format",
		Column:    `a"b`,
		Pattern:   " 'Цена' %.2f ₽\n100% done %% ",
	}
	out, err := s.TransformString(ctx, "formatted", "src", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{" 'Цена' 12.50 ₽\n100% done % "}}, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)

	rule.Pattern = "%1025f"
	_, err = s.TransformString(ctx, "invalid", "src", rule)
	require.Error(t, err)
}

// @D11.13.4 № 037.
func TestHashField(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 (' я🌐  ',42), ('',3), (NULL,4)) t("t""ag",id)`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.hash", Column: `t"ag`}
	out, err := s.TransformString(ctx, "hashed", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		table.Column{Name: `t"ag_hash`, Type: table.String},
		out.Columns[2],
	)
	require.Equal(t, "15f9fdc4dd8ce8046fcd05090a9aa2e6", out.Rows[0][2])
	require.Equal(t, "d41d8cd98f00b204e9800998ecf8427e", out.Rows[1][2])
	require.Nil(t, out.Rows[2][2])

	rule.Algorithm = "hash"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)

	want, err := s.Materialize(
		ctx,
		"expected",
		`SELECT *, hash("t""ag")::VARCHAR AS "t""ag_hash" FROM src`,
	)
	require.NoError(t, err)
	require.Equal(t, want.Rows, out.Rows)
	require.Len(t, out.Rows[2][2], 20)

	rule.Column = "id"
	rule.Algorithm = "sha256"
	out, err = s.TransformString(ctx, "number_input", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		"73475cb40a568e8da8a045ced110137e159f890ac4da883b6b17dc651b3a8049",
		out.Rows[0][2],
	)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.1 № 037.
func TestTextMatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT "t""ag" COLLATE NOCASE AS "t""ag", id FROM (VALUES
 (' Я🌐''%_ ',42), (' я🌐''%_ ',3), (' Я🌐''XY ',4), ('',5), (NULL,6)) t("t""ag",id)`,
	)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.text.match",
		Column:    `t"ag`,
		Needle:    " Я🌐'%_ ",
	}
	out, err := s.TransformString(ctx, "matched", "src", rule)
	require.NoError(t, err)

	for i, want := range []any{true, false, false, false, nil} {
		require.Equal(t, want, out.Rows[i][2])
	}

	rule.Column, rule.Mode, rule.Needle = "id", "ends_with", "2"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, true, out.Rows[0][2])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.2 № 037.
func TestTextReplace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT tag COLLATE NOCASE AS tag, 42 AS id FROM (VALUES
 (' Я🌐''%_  Я🌐''%_ '),(' я🌐''%_ '),(''),(NULL),('aaa')) t(tag)`,
	)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation:   "xf.text.replace",
		Column:      "tag",
		Search:      " Я🌐'%_ ",
		Replacement: "$1\\n",
	}
	out, err := s.TransformString(ctx, "changed", "src", rule)
	require.NoError(t, err)

	for i, want := range []any{"$1\\n$1\\n", " я🌐'%_ ", "", nil, "aaa"} {
		require.Equal(t, want, out.Rows[i][0])
	}

	rule.Search, rule.Replacement = "aa", ""
	out, err = s.TransformString(ctx, "deleted", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "a", out.Rows[4][0])

	rule.Column, rule.Search = "id", "2"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "4", out.Rows[0][1])

	_, err = s.Materialize(
		ctx,
		"sizes",
		`SELECT repeat('x',262144) AS exact_size, repeat('x',262144)||'!' AS too_big, repeat('x',1048577) AS large`,
	)
	require.NoError(t, err)

	rule.Column, rule.Search, rule.Replacement = "exact_size", "x", "🌐"
	out, err = s.TransformString(ctx, "boundary", "sizes", rule)
	require.NoError(t, err)
	require.Len(t, out.Rows[0][0], 1<<20)

	rule.Column = "too_big"
	_, err = s.TransformString(ctx, "over", "sizes", rule)
	require.Error(t, err)

	rule.Column, rule.Replacement = "large", ""
	out, err = s.TransformString(ctx, "shrunk", "sizes", rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows[0][2])

	rule.Search = "y"
	_, err = s.TransformString(ctx, "unchanged", "sizes", rule)
	require.Error(t, err)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sizes", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.3 № 037.
func TestRegexMatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT tag COLLATE NOCASE AS tag, 42 AS id FROM (VALUES
 (' Я🌐''. '),(' я🌐''. '),(' Я🌐''x '),(''),(NULL)) t(tag)`,
	)
	require.NoError(t, err)

	for _, tc := range []struct {
		name, pattern string
		want          []any
	}{
		{"partial", `Я🌐'\.`, []any{true, false, false, false, nil}},
		{"fold", `(?i)^ Я🌐'\. $`, []any{true, true, false, false, nil}},
		{"empty", "^$", []any{false, false, false, true, nil}},
	} {
		rule := duck.StringRule{
			Operation: "xf.regex.match",
			Column:    "tag",
			Pattern:   tc.pattern,
		}
		out, transformErr := s.TransformString(ctx, tc.name, "src", rule)
		require.NoError(t, transformErr)

		for i, want := range tc.want {
			require.Equal(t, want, out.Rows[i][0], tc.name)
		}
	}

	rule := duck.StringRule{
		Operation: "xf.regex.match",
		Column:    "id",
		Pattern:   `^\d{2}$`,
	}
	out, err := s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, true, out.Rows[0][1])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.4 № 037.
func TestRegexExtract(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT tag COLLATE NOCASE AS tag, 42 AS id FROM (VALUES
 (' Я🌐''. Я🌐''.'),(' я🌐''.'),(''),(NULL)) t(tag)`,
	)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.regex.extract",
		Column:    "tag",
		Pattern:   `Я(🌐)'\.(x)?`,
	}
	out, err := s.TransformString(ctx, "whole", "src", rule)
	require.NoError(t, err)

	for i, want := range []any{"Я🌐'.", "", "", nil} {
		require.Equal(t, want, out.Rows[i][0])
	}

	rule.Pattern = "(?i)" + rule.Pattern
	rule.GroupIndex = 2
	out, err = s.TransformString(ctx, "missing", "src", rule)
	require.NoError(t, err)
	require.Equal(t, []any{"", int64(42)}, out.Rows[0])

	rule.GroupNames = " p'art "
	out, err = s.TransformString(ctx, "named", "src", rule)
	require.NoError(t, err)

	for i, want := range []any{`{"p'art":"🌐"}`, `{"p'art":"🌐"}`, `{"p'art":""}`, nil} {
		require.Equal(t, want, out.Rows[i][0])
	}

	rule.Column, rule.Pattern = "id", `(4)(2)()()()()()()()()`
	rule.GroupNames = "a,b,c,d,e,f,g,h,i,j"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.JSONEq(
		t,
		`{"a":"4","b":"2","c":"","d":"","e":"","f":"","g":"","h":"","i":"","j":""}`,
		out.Rows[0][1].(string),
	)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.5 № 037.
func TestRegexReplace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT tag COLLATE NOCASE AS tag, 42 AS id FROM
 (VALUES ('Я''Я'),('я'),(''),(NULL)) t(tag)`,
	)
	require.NoError(t, err)

	for _, tc := range []struct {
		name, pattern, replacement string
		want                       []any
	}{
		{"groups", `(Я)(')?`, `\1\1\2\0`, []any{"ЯЯ'Я'ЯЯЯ", "я", "", nil}},
		{"literal", "(?i)я", `\\'$1`, []any{`\'$1'\'$1`, `\'$1`, "", nil}},
		{"empty_match", "()", "!", []any{"!Я!'!Я!", "!я!", "!", nil}},
		{"delete", "Я", "", []any{"'", "я", "", nil}},
	} {
		rule := duck.StringRule{
			Operation:   "xf.regex",
			Column:      "tag",
			Pattern:     tc.pattern,
			Replacement: tc.replacement,
		}
		out, transformErr := s.TransformString(ctx, tc.name, "src", rule)
		require.NoError(t, transformErr)

		for i, want := range tc.want {
			require.Equal(t, want, out.Rows[i][0], tc.name)
		}
	}

	rule := duck.StringRule{
		Operation:   "xf.regex",
		Column:      "id",
		Pattern:     `(4)(2)`,
		Replacement: `\2\1`,
	}
	out, err := s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "24", out.Rows[0][1])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.14.5 № 037.
func TestRegexReplaceLimit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sizes", `SELECT repeat('x',262144) AS plain,
 repeat('Я',1024) AS captured, repeat('x',1048577) AS large`)
	require.NoError(t, err)

	for i, tc := range []struct {
		column, pattern, replacement string
	}{
		{"plain", "x", "🌐"},
		{"captured", "((.+))", strings.Repeat(`\1\2`, 256)},
	} {
		rule := duck.StringRule{
			Operation:   "xf.regex",
			Column:      tc.column,
			Pattern:     tc.pattern,
			Replacement: tc.replacement,
		}
		out, transformErr := s.TransformString(
			ctx,
			"exact_"+tc.column,
			"sizes",
			rule,
		)
		require.NoError(t, transformErr)
		require.Len(t, out.Rows[0][i], 1<<20)

		_, err = s.Materialize(
			ctx,
			"extra_"+tc.column,
			"SELECT "+tc.column+" || '!' AS "+tc.column+" FROM sizes",
		)
		require.NoError(t, err)

		_, err = s.TransformString(
			ctx,
			"over_"+tc.column,
			"extra_"+tc.column,
			rule,
		)
		require.Error(t, err)
	}

	rule := duck.StringRule{
		Operation: "xf.regex",
		Column:    "large",
		Pattern:   "x+",
	}
	out, err := s.TransformString(ctx, "shrunk", "sizes", rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows[0][2])

	rule.Pattern = "y"
	_, err = s.TransformString(ctx, "unchanged", "sizes", rule)
	require.Error(t, err)
}

// @D11.15.1 № 037.
func TestURLParse(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT url COLLATE NOCASE AS url, 42 AS id FROM (VALUES
 ('Git+SSH://Пример.рф:08443/путь%20А?a=1&b=2#итог'), ('example.org//news'), ('/news?x'), ('//example.org//news'),
 ('//user:pass@example.org/news?x#z'), ('//[::1]:443/page'), ('//org:bad/news'),
 ('https://user@example.org/'), ('https://user:pass@example.org/'), ('https://[::1]:80/'),
 ('https://host:bad/'), ('a b'), ('a' || chr(160) || 'b'), (''), (NULL)) t(url)`,
	)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.url.parse", Column: "url"}
	for _, tc := range []struct{ kind, full, bare, relative string }{
		{"scheme", "Git+SSH", "", ""},
		{"host", "Пример.рф", "example.org", ""},
		{"port", "08443", "", ""},
		{"path", "/путь%20А", "//news", "/news"},
		{"query", "a=1&b=2", "", "x"},
		{"fragment", "итог", "", ""},
	} {
		rule.Kind = tc.kind

		out, parseErr := s.TransformString(ctx, "parsed_"+tc.kind, "src", rule)
		require.NoError(t, parseErr)

		require.Equal(t, tc.full, out.Rows[0][2])
		require.Equal(t, tc.bare, out.Rows[1][2])
		require.Equal(t, tc.relative, out.Rows[2][2])
		require.Equal(t, tc.bare, out.Rows[3][2])
		require.Nil(t, out.Rows[len(out.Rows)-1][2])

		for _, row := range out.Rows[4 : len(out.Rows)-1] {
			//nolint:testifylint // Empty принимает и NULL.
			require.Equal(t, "", row[2], "%s: %v", tc.kind, row[0])
		}
	}

	rule.Column, rule.Kind = "id", ""

	out, err := s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "42", out.Rows[0][2])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// № 037 @D11.15.4.
func TestTextPadding(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT 42 AS id, 'е́' AS code`)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.text.padding",
		Column:    "id",
		Length:    new(5.0),
		Fill:      "0",
	}
	out, err := s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "00042", out.Rows[0][0])

	rule.Column, rule.Length = "code", new(1.0)
	out, err = s.TransformString(ctx, "short", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "е", out.Rows[0][1])

	rule.Length, rule.Fill = new(1024.0), strings.Repeat("🌐", 1024)
	out, err = s.TransformString(ctx, "long", "src", rule)
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("🌐", 1022)+"е́", out.Rows[0][1])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// № 037 @D11.15.5.
func TestTextReverse(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT 120 AS id, * FROM (VALUES
 (' яé👩‍💻👍🏽'), (E'A\r\nB'), (''), (NULL)) t(code)`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.text.reverse", Column: "code"}
	out, err := s.TransformString(ctx, "rev", "src", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{
			int64(120),
			"👍🏽👩‍💻éя ",
		},
		{int64(120), "B\n\rA"},
		{int64(120), ""},
		{int64(120), nil},
	}, out.Rows)

	rule.Column = "id"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "021", out.Rows[0][0])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// № 037 @D11.15.6.
func TestTextRepeat(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		"SELECT 42 AS id, * FROM (VALUES (' я🌐'), (''), (NULL)) t(code)",
	)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.text.repeat", Column: "code"}
	out, err := s.TransformString(ctx, "twice", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(42), " я🌐 я🌐"}, {int64(42), ""}, {int64(42), nil}},
		out.Rows,
	)

	count := 0.0

	rule.Count = &count
	out, err = s.TransformString(ctx, "zero", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(42), ""}, {int64(42), ""}, {int64(42), nil}},
		out.Rows,
	)

	rule.Column = "id"
	count = 3
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "424242", out.Rows[0][0])

	_, err = s.Materialize(ctx, "unicode", "SELECT 'я' AS code")
	require.NoError(t, err)

	rule.Column = "code"
	count = 1 << 19
	out, err = s.TransformString(ctx, "boundary", "unicode", rule)
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("я", 1<<19), out.Rows[0][0])

	count++

	_, err = s.TransformString(ctx, "overflow", "unicode", rule)
	require.ErrorContains(t, err, "text too long")

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// № 037 @D11.15.7.
func TestTextSlug(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT 120 AS id, * FROM (VALUES
 ('Щука и ёж!'), ('Отчёт за 2026'), ('--API__ 🐟 / №42!'), ('aЬЪБ--東京-z'),
 ('А Б В Г Д Е Ё Ж З И Й К Л М Н О П Р С Т У Ф Х Ц Ч Ш Щ Ы Э Ю Я'),
 ('!!!'), (''), (NULL)) t(code)`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.text.slug", Column: "code"}
	out, err := s.TransformString(ctx, "slug", "src", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{int64(120), "shchuka-i-ezh"},
		{int64(120), "otchet-za-2026"},
		{int64(120), "api-42"},
		{int64(120), "ab-z"},
		{
			int64(120),
			"a-b-v-g-d-e-e-zh-z-i-y-k-l-m-n-o-p-r-s-t-u-f-kh-ts-ch-sh-shch-y-e-yu-ya",
		},
		{int64(120), ""},
		{int64(120), ""},
		{int64(120), nil},
	}, out.Rows)

	rule.Column = "id"
	out, err = s.TransformString(ctx, "numeric", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "120", out.Rows[0][0])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.15.8 № 037.
func TestTextStripHTML(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('<p>А &amp; Б</p><p>В<br>Г</p>'),
 ('<script>x()</script><style>b{}</style>'),
 ('<b title="a > b">2 < 3 > 1</b><!--x-->'),
 ('&lt;b&gt; &#65; &amp;lt;'),
 ('<p>А<b>Б</b></p><div>В<br><br>Г  <br>Д</div>'),
 ('  А&nbsp;<br/>Б<br>&#8195;В '),
 ('<table><tr><th>А</th><td>Б</td></tr></table>'),
 (E'X\r\n<br>Y'),
 ('A<SCRIPT/>if (x < 2) {}</SCRIPT>B<style>hidden'),
 ('<b></b>'), (''), (NULL)) t(note)`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.text.strip_html", Column: "note"}
	out, err := s.TransformString(ctx, "plain", "src", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{"А & Б В Г"},
		{""},
		{"2 < 3 > 1"},
		{"<b> A &lt;"},
		{"АБ В Г  Д"},
		{"  А\u00a0Б\u2003В "},
		{"А Б"},
		{"X\r\nY"},
		{"AB"},
		{""},
		{""},
		{nil},
	}, out.Rows)

	_, err = s.Materialize(ctx, "num", "SELECT 120 AS note")
	require.NoError(t, err)

	out, err = s.TransformString(ctx, "numeric", "num", rule)
	require.NoError(t, err)
	require.Equal(t, "120", out.Rows[0][0])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.17.1 № 037.
func TestNumericRound(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", `SELECT * FROM (VALUES
		(15, 1.25), (-15, -1.25), (9223372036854775807, 'NaN'::DOUBLE),
		(NULL, 'inf'::DOUBLE), (0, '-inf'::DOUBLE)) t(id,amount)`)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.num.round",
		Column:    "id",
		Decimals:  -1,
	}

	_, err = s.TransformString(ctx, "tens", "sales", rule)
	require.NoError(t, err)

	rule.Column, rule.Decimals = "amount", 1

	out, err := s.TransformString(ctx, "rounded", "tens", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{int64(20), 1.3},
		{int64(-20), -1.3},
		{nil, nil},
		{nil, nil},
		{int64(0), nil},
	}, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	for _, rule.Decimals = range []float64{-19, 0.5, 19} {
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)
	}
}

// @D11.17.2 № 037.
func TestNumericMod(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", `SELECT * FROM (VALUES
		('NaN'::DOUBLE), ('inf'::DOUBLE), ('-inf'::DOUBLE), (NULL), (-7.25)) t(v)`)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.num.mod",
		Column:    "v",
		Divisor:   "2.5",
	}
	out, err := s.TransformString(ctx, "rest", "sales", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{nil}, {nil}, {nil}, {nil}, {-2.25}}, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	_, err = s.Materialize(
		ctx,
		"lists",
		"SELECT [1.25::DECIMAL(8,2)] AS v WHERE FALSE",
	)
	require.NoError(t, err)

	_, err = s.TransformString(ctx, "bad_list", "lists", rule)
	require.Error(t, err)

	for _, rule.Divisor = range []string{"0", "-0.00", "1 + 1", "1e10", strings.Repeat("9", 39)} {
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)
	}
}

// @D11.17.3 № 037.
func TestNumericAbs(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", `SELECT * FROM (VALUES
		('NaN'::DOUBLE), ('inf'::DOUBLE), ('-inf'::DOUBLE), (NULL), (-7.25)) t(v)`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.num.abs", Column: "v"}
	out, err := s.TransformString(ctx, "magnitude", "sales", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{nil}, {nil}, {nil}, {nil}, {7.25}}, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.17.4 № 037.
func TestNumericLog(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"sales",
		"SELECT 9007199254740993::DECIMAL(16,0) AS v",
	)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation:    "xf.num.log",
		Column:       "v",
		OutputColumn: "score",
	}
	out, err := s.TransformString(ctx, "scores", "sales", rule)
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", out.Rows[0][0])
	require.InDelta(t, math.Log(9007199254740993), out.Rows[0][1], 1e-14)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	_, err = s.Materialize(ctx, "texts", "SELECT '2' AS v")
	require.NoError(t, err)

	_, err = s.TransformString(ctx, "bad_text", "texts", rule)
	require.Error(t, err)

	for _, base := range []float64{-1, 0, 1, math.NaN(), math.Inf(1)} {
		rule.Base = &base
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)
	}
}

// @D11.17.5 № 037.
func TestNumericPower(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", "SELECT 2 AS v")
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.num.power", Column: "v"}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	for _, exponent := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		rule.Exponent = &exponent
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)
	}
}

// @D11.17.6 @D11.17.7 № 037.
func TestNumericSqrtAndBucketize(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", "SELECT '9' AS label, 9 AS area")
	require.NoError(t, err)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	for _, operation := range []string{"xf.num.sqrt", "xf.num.bucketize"} {
		rule := duck.StringRule{Operation: operation, Column: "label"}

		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)

		rule.Column = "area"
		_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
		require.ErrorIs(t, err, context.Canceled)
	}
}
