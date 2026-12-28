package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.03.3 № 037.
func TestOrderPrecision(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT id AS __prism_position, amount::DECIMAL(18,4) AS "a""b",
 make_timestamp_ns(id) AS stamp, [id] AS items
 FROM (VALUES (1,99999999999999.1235),(2,99999999999999.1234),(3,99999999999999.1234)) t(id,amount)`,
	)
	require.NoError(t, err)

	rule := duck.OrderRule{
		OrderBy: []duck.OrderKey{
			{Column: `a"b`},
			{Column: "stamp", Direction: "desc"},
		},
	}
	out, err := s.Order(ctx, "ordered", "src", input, rule)
	require.NoError(t, err)
	require.Equal(t, input.Columns, out.Columns)
	require.Equal(
		t,
		[][]any{input.Rows[2], input.Rows[1], input.Rows[0]},
		out.Rows,
	)

	next, err := s.Materialize(
		ctx,
		"check_rows",
		`SELECT __prism_position,"a""b"::VARCHAR,epoch_ns(stamp) FROM ordered`,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{int64(3), "99999999999999.1234", int64(3)},
		{int64(2), "99999999999999.1234", int64(2)},
		{int64(1), "99999999999999.1235", int64(1)},
	}, next.Rows)

	empty, err := s.Materialize(ctx, "no_rows", "SELECT * FROM src WHERE false")
	require.NoError(t, err)

	zero := 0.0
	for _, key := range []duck.OrderKey{{Column: "items"}, {Column: "missing"}, {Column: "stamp", Direction: "desc, items"}, {Column: "stamp", Nulls: "unknown"}} {
		_, err = s.Order(
			ctx,
			"bad",
			"no_rows",
			empty,
			duck.OrderRule{OrderBy: []duck.OrderKey{key}, Count: &zero},
		)
		require.Error(t, err)
	}

	one := 1.0
	for _, group := range []string{"items", "missing"} {
		_, err = s.Order(ctx, "bad", "no_rows", empty, duck.OrderRule{
			Rank:    true,
			GroupBy: []string{group},
			OrderBy: rule.OrderBy,
			Count:   &one,
		})
		require.Error(t, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Order(cancelled, "cancelled", "src", input, rule)
	require.ErrorIs(t, err, context.Canceled)
}
