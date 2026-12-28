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

	rule = duck.WindowRule{
		Operation:    "xf.rank",
		OrderBy:      []duck.OrderKey{{Column: "n"}},
		OutputColumn: "place",
	}
	_, err = s.Window(ctx, "places", "src", input, rule)
	require.ErrorContains(t, err, "100000")

	rule.GroupBy = []string{"g"}
	out, err = s.Window(ctx, "places", "src", input, rule)
	require.NoError(t, err)
	require.Len(t, out.Rows, 100001)
	require.Equal(t, int64(1), out.Rows[99999][2])
}

// @D11.12.1 № 037.
func TestWindowPositions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(ctx, "src", `SELECT *, id::DECIMAL(8,2) d FROM
 (VALUES (1,NULL,NULL),(1,NULL,2),(1,3,3),(1,4,4),(2,5,NULL)) t(g,k,id)`)
	require.NoError(t, err)

	order := []duck.OrderKey{
		{Column: "g"},
		{Column: "k", Direction: "desc", Nulls: "first"},
	}
	for _, tc := range []struct {
		name string
		rule duck.WindowRule
		want []any
	}{
		{"ranked", duck.WindowRule{Operation: "xf.rank"}, []any{int64(1), int64(1), int64(4), int64(3), int64(5)}},
		{"dense", duck.WindowRule{Operation: "xf.denserank"}, []any{int64(1), int64(1), int64(3), int64(2), int64(4)}},
		{"parts", duck.WindowRule{Operation: "xf.ntile", Buckets: new(2.0)}, []any{int64(1), int64(1), int64(2), int64(1), int64(2)}},
		{"many", duck.WindowRule{Operation: "xf.ntile", Buckets: new(100000.0)}, []any{int64(1), int64(2), int64(4), int64(3), int64(5)}},
		{"same", duck.WindowRule{Operation: "xf.lag", Column: "d", Offset: new(0.0)}, []any{nil, 2.0, 3.0, 4.0, nil}},
		{"outside", duck.WindowRule{Operation: "xf.lead", Column: "id", Offset: new(100000.0)}, make([]any, 5)},
		{"firstval", duck.WindowRule{Operation: "xf.first", Column: "id"}, make([]any, 5)},
		{"lastval", duck.WindowRule{Operation: "xf.last", Column: "id"}, make([]any, 5)},
	} {
		tc.rule.OrderBy = order
		tc.rule.OutputColumn = "__prism_position"

		out, windowErr := s.Window(ctx, tc.name, "src", input, tc.rule)
		require.NoError(t, windowErr, tc.name)

		for i, want := range tc.want {
			require.Equal(t, want, out.Rows[i][4], tc.name)
		}
	}

	next, err := s.Materialize(
		ctx,
		"types",
		"SELECT DISTINCT typeof(__prism_position) FROM same",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(8,2)"}}, next.Rows)

	empty, err := s.Materialize(ctx, "empty", "SELECT * FROM src WHERE false")
	require.NoError(t, err)

	for _, rule := range []duck.WindowRule{
		{Operation: "xf.rownum", OrderBy: order, OutputColumn: "ID"},
		{Operation: "xf.rownum", OutputColumn: "n"},
		{Operation: "xf.lag", OrderBy: order, Column: "id", OutputColumn: "n"},
		{Operation: "xf.lead", OrderBy: order, Column: "id", OutputColumn: "n", Offset: new(-1.0)},
		{Operation: "xf.ntile", OrderBy: order, OutputColumn: "n", Buckets: new(0.0)},
		{Operation: "xf.ntile", OrderBy: order, OutputColumn: "n", Buckets: new(1.5)},
		{Operation: "xf.ntile", OrderBy: order, OutputColumn: "n", Buckets: new(100001.0)},
	} {
		_, err = s.Window(ctx, "bad", "empty", empty, rule)
		require.Error(t, err)
	}
}

func TestWindowTimestampPrecision(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		"SELECT 1 AS id, make_timestamp_ns(1) AS stamp",
	)
	require.NoError(t, err)

	rule := duck.WindowRule{
		Operation:    "xf.first",
		Column:       "stamp",
		OrderBy:      []duck.OrderKey{{Column: "id"}},
		OutputColumn: "start",
	}
	out, err := s.Window(ctx, "exact", "src", input, rule)
	require.NoError(t, err)
	require.Equal(t, input.Rows[0][1], out.Rows[0][2])

	require.NoError(t, s.Register(ctx, "registered", input))

	_, err = s.Window(ctx, "truncated", "registered", input, rule)
	require.Error(t, err)

	count := duck.WindowRule{Func: "count", Column: "stamp", OutputColumn: "n"}

	out, err = s.Window(ctx, "counted", "registered", input, count)
	require.NoError(t, err)
	require.Equal(t, int64(1), out.Rows[0][2])
}
