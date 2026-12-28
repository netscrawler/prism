package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.10.2 № 037.
func TestWindow(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT *, 1.25::DECIMAL(6,2) d FROM (VALUES (NULL,1,NULL),(NULL,1,1),('B',1,NULL),(NULL,2,9007199254740992)) t(g,k,"a""b")`,
	)
	require.NoError(t, err)

	rule := duck.WindowRule{
		GroupBy:      []string{"g"},
		OrderBy:      []duck.OrderKey{{Column: "k"}},
		Column:       `a"b`,
		OutputColumn: "__prism_position",
		Cumulative:   true,
	}
	for _, tc := range []struct {
		fn   string
		want []any
	}{
		{"sum", []any{nil, int64(1), nil, int64(9007199254740993)}},
		{"count", []any{int64(0), int64(1), int64(0), int64(2)}},
		{"min", []any{nil, int64(1), nil, int64(1)}},
		{"max", []any{nil, int64(1), nil, int64(9007199254740992)}},
		{"avg", []any{nil, float64(1), nil, float64(4503599627370496)}},
	} {
		rule.Func = tc.fn

		out, windowErr := s.Window(ctx, tc.fn, "src", input, rule)
		require.NoError(t, windowErr)

		for i, want := range tc.want {
			require.Equal(t, input.Rows[i], out.Rows[i][:4])
			require.Equal(t, want, out.Rows[i][4])
		}
	}

	rule = duck.WindowRule{Column: "d", Func: "sum", OutputColumn: "total"}

	out, err := s.Window(ctx, "decimals", "src", input, rule)
	require.NoError(t, err)
	require.Equal(t, "5.00", out.Rows[0][4])

	next, err := s.Materialize(
		ctx,
		"next",
		"SELECT DISTINCT typeof(total) FROM decimals",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(38,2)"}}, next.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Window(cancelled, "cancelled", "src", input, rule)
	require.ErrorIs(t, err, context.Canceled)
}

func TestWindowLimit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		"SELECT i<100000 AS g, NULL::INTEGER n FROM range(100001) t(i)",
	)
	require.NoError(t, err)

	rule := duck.WindowRule{Column: "n", Func: "count", OutputColumn: "total"}
	out, err := s.Window(ctx, "result", "src", input, rule)
	require.ErrorContains(t, err, "100000")
	require.Nil(t, out)

	rule.GroupBy = []string{"g"}
	out, err = s.Window(ctx, "result", "src", input, rule)
	require.NoError(t, err)
	require.Len(t, out.Rows, 100001)
}
