package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.04 № 037.
func TestGroupValues(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT 1 AS __prism_position, key AS "a""b", n, 99999999999999.1234::DECIMAL(18,4) d FROM (VALUES (NULL,NULL),(1,4),(NULL,2),(NULL,2),(1,NULL),(NULL,5)) t(key,n)`,
	)
	require.NoError(t, err)

	rule := duck.GroupRule{GroupBy: []string{`a"b`, "__prism_position"}}
	for _, f := range []string{"count_distinct", "approx_count_distinct", "min", "max", "avg", "first", "last", "array_agg"} {
		rule.Aggregations = append(
			rule.Aggregations,
			duck.Aggregation{Func: f, Column: "n", Output: f},
		)
	}

	rule.Aggregations = append(
		rule.Aggregations,
		duck.Aggregation{Func: "sum", Column: "d", Output: `s"um`},
	)

	out, err := s.GroupBy(ctx, "grouped", "src", input, rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{
			nil,
			int64(1),
			int64(2),
			int64(2),
			int64(2),
			int64(5),
			float64(3),
			nil,
			int64(5),
			"[null,2,2,5]",
			"399999999999996.4936",
		},
		{
			int64(1),
			int64(1),
			int64(1),
			int64(1),
			int64(4),
			int64(4),
			float64(4),
			int64(4),
			nil,
			"[4,null]",
			"199999999999998.2468",
		},
	}, out.Rows)

	next, err := s.Materialize(
		ctx,
		"result",
		`SELECT typeof(array_agg),array_agg[2],"s""um"::VARCHAR FROM grouped`,
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{
			{"INTEGER[]", int64(2), "399999999999996.4936"},
			{"INTEGER[]", nil, "199999999999998.2468"},
		},
		next.Rows,
	)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.GroupBy(cancelled, "cancelled", "src", input, rule)
	require.ErrorIs(t, err, context.Canceled)
}

func TestGroupPrecision(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES (9007199254740992),(1)) t(n)`,
	)
	require.NoError(t, err)

	rule := duck.GroupRule{
		Aggregations: []duck.Aggregation{
			{Func: "sum", Column: "n", Output: "__prism_position"},
		},
	}
	out, err := s.GroupBy(ctx, "result", "src", input, rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(9007199254740993)}}, out.Rows)
}

func TestGroupDecimalAndList(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT 1.25::DECIMAL(6,2) d, xs FROM (VALUES ([1]),(NULL),([])) t(xs)`,
	)
	require.NoError(t, err)

	out, err := s.GroupBy(ctx, "grouped", "src", input, duck.GroupRule{
		GroupBy: []string{"d"},
		Aggregations: []duck.Aggregation{
			{Func: "min", Column: "d", Output: "lowest"},
			{Func: "count", Column: "xs", Output: "lists"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, [][]any{{"1.25", "1.25", int64(2)}}, out.Rows)

	next, err := s.Materialize(
		ctx,
		"result",
		"SELECT typeof(d), typeof(lowest) FROM grouped",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(6,2)", "DECIMAL(6,2)"}}, next.Rows)
}

// @D11.10.1 № 037.
func TestSubtotalLimit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	rule := duck.GroupRule{
		Subtotals: "cube",
		GroupBy:   []string{"__prism_position"},
		Aggregations: []duck.Aggregation{
			{Func: "first", Column: "grouping_id", Output: "n"},
		},
	}
	input, err := s.Materialize(
		ctx,
		"src",
		"SELECT i AS __prism_position, 100000-i AS grouping_id FROM range(100000) t(i)",
	)
	require.NoError(t, err)

	out, err := s.GroupBy(ctx, "grouped", "src", input, rule)
	require.ErrorContains(t, err, "100000")
	require.Nil(t, out)

	input, err = s.Materialize(
		ctx,
		"smaller",
		"SELECT * FROM src WHERE __prism_position<99999",
	)
	require.NoError(t, err)

	out, err = s.GroupBy(ctx, "grouped", "smaller", input, rule)
	require.NoError(t, err)
	require.Len(t, out.Rows, 100000)
	require.Equal(t, []any{int64(0), int64(100000), int64(0)}, out.Rows[0])
	require.Equal(t, []any{nil, int64(100000), int64(1)}, out.Rows[99999])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.GroupBy(cancelled, "cancelled", "smaller", input, rule)
	require.ErrorIs(t, err, context.Canceled)
}
