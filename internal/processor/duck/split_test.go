package duck_test

import (
	"context"
	"testing"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.13.1 № 037.
func TestSplit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	const query = `SELECT * FROM (VALUES
		('чай||кофе|', 42), ('вода', 1), ('', 2), (NULL, 3)
	) t(tags,id)`

	input, err := s.Materialize(ctx, "orders", query)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation:    "xf.split",
		Column:       "tags",
		Separator:    "|",
		OutputColumn: "parts",
	}
	out, err := s.TransformString(ctx, "added", "orders", rule)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "tags", Type: table.String},
		{Name: "id", Type: table.Integer},
		{Name: "parts", Type: table.String},
	}, out.Columns)
	require.Equal(t, [][]any{
		{"чай||кофе|", int64(42), `["чай","","кофе",""]`},
		{"вода", int64(1), `["вода"]`},
		{"", int64(2), `[""]`},
		{nil, int64(3), nil},
	}, out.Rows)

	_, err = s.Materialize(ctx, "empty", query+" WHERE false")
	require.NoError(t, err)

	empty, err := s.TransformString(ctx, "no_rows", "empty", rule)
	require.NoError(t, err)
	require.Empty(t, empty.Rows)
	require.Equal(t, out.Columns, empty.Columns)

	replaced, err := s.TransformString(
		ctx,
		"digits",
		"orders",
		duck.StringRule{Operation: "xf.split", Column: "id"},
	)
	require.NoError(t, err)
	require.Equal(
		t,
		table.Column{Name: "id", Type: table.String},
		replaced.Columns[1],
	)
	require.Equal(t, []any{"чай||кофе|", `["4","2"]`}, replaced.Rows[0])

	original, err := s.Materialize(ctx, "original", "SELECT * FROM orders")
	require.NoError(t, err)
	require.Equal(t, input, original)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "orders", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.13.1 № 037.
func TestSplitLiteral(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT 'я🌐' AS "a""b", 'x .'' y.z' AS words`,
	)
	require.NoError(t, err)

	out, err := s.TransformString(
		ctx,
		"letters",
		"src",
		duck.StringRule{Operation: "xf.split", Column: `a"b`},
	)
	require.NoError(t, err)
	require.Equal(t, []any{`["я","🌐"]`, "x .' y.z"}, out.Rows[0])

	out, err = s.TransformString(
		ctx,
		"literal",
		"src",
		duck.StringRule{
			Operation:    "xf.split",
			Column:       "words",
			Separator:    " .' ",
			OutputColumn: `p"q`,
		},
	)
	require.NoError(t, err)
	require.Equal(t, `p"q`, out.Columns[2].Name)
	require.Equal(t, `["x","y.z"]`, out.Rows[0][2])
}

// @D11.15.9 № 037.
func TestTextToColumns(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT ' чай''🌐кофе''🌐' AS "a""b"`)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation:     "xf.text.tocolumns",
		Column:        `a"b`,
		Delimiter:     "'🌐",
		OutputColumns: ` a"b, select, tail `,
		DropSource:    true,
	}
	out, err := s.TransformString(ctx, "parts", "src", rule)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: `a"b`, Type: table.String},
		{Name: "select", Type: table.String},
		{Name: "tail", Type: table.String},
	}, out.Columns)
	require.Equal(t, [][]any{{" чай", "кофе", nil}}, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "src", rule)
	require.ErrorIs(t, err, context.Canceled)
}
