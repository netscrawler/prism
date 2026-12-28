package duck_test

import (
	"context"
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
