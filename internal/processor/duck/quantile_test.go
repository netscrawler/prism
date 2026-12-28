package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.10.3 № 037.
func TestApproxQuantile(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES (NULL,1,NULL),('A',1,NULL),(NULL,1,1),(NULL,1,2)) t(g,k,"a""b")`,
	)
	require.NoError(t, err)

	q := 0.5
	rule := duck.GroupRule{
		GroupBy: []string{"k", "g"},
		Aggregations: []duck.Aggregation{
			{
				Func:     "approx_quantile",
				Column:   `a"b`,
				Output:   "estimate",
				Quantile: &q,
			},
		},
	}
	out, err := s.GroupBy(ctx, "grouped", "src", input, rule)
	require.NoError(t, err)
	require.Len(t, out.Rows, 2)
	require.Equal(t, []any{int64(1), nil}, out.Rows[0][:2])
	require.InDelta(t, 1.5, out.Rows[0][2], 1e-6)
	require.Equal(t, []any{int64(1), "A", nil}, out.Rows[1])

	next, err := s.Materialize(
		ctx,
		"next",
		"SELECT DISTINCT typeof(k),typeof(estimate) FROM grouped",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"INTEGER", "DOUBLE"}}, next.Rows)

	rule.GroupBy = nil
	for _, tc := range []struct {
		name        string
		level, want float64
	}{{"low", 0, 1}, {"high", 1, 2}, {"p95", 0.95, 2}} {
		q = tc.level
		out, err = s.GroupBy(ctx, tc.name, "src", input, rule)
		require.NoError(t, err)
		require.InDelta(t, tc.want, out.Rows[0][0], 1e-6)
	}

	empty, err := s.Materialize(ctx, "empty", "SELECT * FROM src WHERE false")
	require.NoError(t, err)

	out, err = s.GroupBy(ctx, "all_rows", "empty", empty, rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{nil}}, out.Rows)

	rule.GroupBy = []string{"g"}
	out, err = s.GroupBy(ctx, "no_groups", "empty", empty, rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.GroupBy(cancelled, "cancelled", "src", input, rule)
	require.ErrorIs(t, err, context.Canceled)
}

func TestApproxQuantileLimits(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		"SELECT greatest(i-99999,0) g, greatest(i-100000,0) oversized, i%10001 many, NULL::INTEGER n FROM range(109999) t(i)",
	)
	require.NoError(t, err)

	q := 0.5
	rule := duck.GroupRule{
		Aggregations: []duck.Aggregation{
			{
				Func:     "approx_quantile",
				Column:   "n",
				Output:   "estimate",
				Quantile: &q,
			},
		},
	}

	for _, keys := range [][]string{nil, {"oversized"}, {"many"}} {
		rule.GroupBy = keys

		out, limitErr := s.GroupBy(ctx, "result", "src", input, rule)
		require.Error(t, limitErr)
		require.Nil(t, out)
	}

	rule.GroupBy = []string{"g"}

	out, err := s.GroupBy(ctx, "result", "src", input, rule)
	require.NoError(t, err)
	require.Len(t, out.Rows, 10000)
}
