package duck_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.05 № 037.
func TestJoinCompositeKeys(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	left, err := s.Materialize(
		ctx,
		"a",
		`SELECT id AS __prism_position, val::DECIMAL(18,4) AS "a""b", tag
 FROM (VALUES (7,99999999999999.1234,'x'),(8,99999999999999.1234,'x')) t(id,val,tag)`,
	)
	require.NoError(t, err)

	right, err := s.Materialize(
		ctx,
		"b",
		`SELECT val::DECIMAL(18,4) AS n, tag, [id] AS items
 FROM (VALUES (1,99999999999999.1235,'x'),(2,99999999999999.1234,'y'),(3,99999999999999.1234,'x'),(4,99999999999999.1234,'x')) t(id,val,tag)`,
	)
	require.NoError(t, err)

	rule := duck.JoinRule{
		JoinType: "full",
		Keys: []duck.JoinKey{
			{Left: `a"b`, Right: "n"},
			{Left: "tag", Right: "tag"},
		},
	}
	out, err := s.Join(ctx, "joined", "a", "b", left, right, rule)
	require.NoError(t, err)

	const key = "99999999999999.1234"

	require.Equal(t, [][]any{
		{int64(7), key, "x", "[3]"},
		{int64(7), key, "x", "[4]"},
		{int64(8), key, "x", "[3]"},
		{int64(8), key, "x", "[4]"},
		{nil, "99999999999999.1235", "x", "[1]"},
		{nil, key, "y", "[2]"},
	}, out.Rows)

	next, err := s.Materialize(
		ctx,
		"check_types",
		`SELECT typeof("a""b"),typeof(items),"a""b"::VARCHAR,items[1] FROM joined LIMIT 1`,
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{"DECIMAL(18,4)", "INTEGER[]", key, int64(3)}},
		next.Rows,
	)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Join(cancelled, "cancelled", "a", "b", left, right, rule)
	require.ErrorIs(t, err, context.Canceled)
}

func TestJoinInvalidKeys(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	left, err := s.Materialize(
		ctx,
		"a",
		"SELECT 1 id, [1] xs, 2 amount WHERE false",
	)
	require.NoError(t, err)

	right, err := s.Materialize(
		ctx,
		"b",
		"SELECT 1 id, [1] ys, 2 AMOUNT, 1::BIGINT n WHERE false",
	)
	require.NoError(t, err)

	id := duck.JoinKey{Left: "id", Right: "id"}
	for _, rule := range []duck.JoinRule{
		{JoinType: "semi"},
		{JoinType: "cross", Keys: []duck.JoinKey{id}},
		{JoinType: "left", Keys: []duck.JoinKey{id}},
		{JoinType: "semi", Keys: []duck.JoinKey{{Left: "ID", Right: "id"}}},
		{JoinType: "semi", Keys: []duck.JoinKey{{Left: "id", Right: "n"}}},
		{JoinType: "semi", Keys: []duck.JoinKey{{Left: "xs", Right: "ys"}}},
		{JoinType: "semi", Keys: []duck.JoinKey{id, {Left: "id", Right: "AMOUNT"}}},
		{JoinType: "anti", Keys: []duck.JoinKey{id, {Left: "amount", Right: "id"}}},
	} {
		_, err = s.Join(ctx, "bad", "a", "b", left, right, rule)
		require.Error(t, err, "%+v", rule)
	}

	out, err := s.Join(
		ctx,
		"matched",
		"a",
		"b",
		left,
		right,
		duck.JoinRule{JoinType: "semi", Keys: []duck.JoinKey{id}},
	)
	require.NoError(t, err)
	require.Equal(t, left, out)

	durations := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Duration}},
		Rows:    [][]any{{time.Nanosecond}},
	}
	require.NoError(t, s.Register(ctx, "durations", durations))
	require.NoError(t, s.Register(ctx, "more", durations))

	_, err = s.Join(
		ctx,
		"bad",
		"durations",
		"more",
		durations,
		durations,
		duck.JoinRule{JoinType: "left", Keys: []duck.JoinKey{id}},
	)
	require.Error(t, err)
}

func TestJoinTimePrecision(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	rule := duck.JoinRule{
		JoinType: "full",
		Keys:     []duck.JoinKey{{Left: "id", Right: "id"}},
	}
	source := &table.Table{
		Columns: []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "stamp", Type: table.DateTime},
		},
		Rows: [][]any{{int64(1), time.Unix(0, 1)}},
	}
	require.NoError(t, s.Register(ctx, "src", source))

	empty, err := s.Materialize(
		ctx,
		"empty_src",
		"SELECT 1::BIGINT id WHERE false",
	)
	require.NoError(t, err)

	_, err = s.Join(ctx, "bad_left", "src", "empty_src", source, empty, rule)
	require.Error(t, err)

	_, err = s.Join(ctx, "bad_right", "empty_src", "src", empty, source, rule)
	require.Error(t, err)

	ns, err := s.Materialize(
		ctx,
		"ns",
		"SELECT 1::BIGINT id,make_timestamp_ns(1) stamp",
	)
	require.NoError(t, err)

	left, err := s.Join(ctx, "left_only", "ns", "empty_src", ns, empty, rule)
	require.NoError(t, err)
	require.Equal(t, ns, left)

	right, err := s.Join(ctx, "right_only", "empty_src", "ns", empty, ns, rule)
	require.NoError(t, err)
	require.Equal(t, ns, right)

	next, err := s.Materialize(
		ctx,
		"result",
		"SELECT epoch_ns(stamp) FROM right_only",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, next.Rows)
}
