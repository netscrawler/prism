package duck_test

import (
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.02.2 № 037.
func TestAddColumnExact(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES (3),(0),(NULL)) t("q""ty")`,
	)
	require.NoError(t, err)

	qty := &duck.Expression{Column: `q"ty`}
	value := &duck.Expression{
		Type:  "decimal",
		Value: "99999999999999.12344999999999999999999999",
	}
	rule := duck.AddColumnRule{
		Column:     "total",
		TargetType: "decimal",
		Expression: &duck.Expression{
			Op:    "mul",
			Left:  &duck.Expression{Op: "div", Left: value, Right: qty},
			Right: qty,
		},
	}
	got, err := s.AddColumn(ctx, "out1", "src", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(3), "99999999999999.1234"}, {int64(0), nil}, {nil, nil}},
		got.Rows,
	)

	next, err := s.Materialize(
		ctx,
		"check1",
		"SELECT DISTINCT typeof(total) FROM out1",
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(18,4)"}}, next.Rows)

	rule.OnError = "fail"
	_, err = s.AddColumn(ctx, "out2", "src", rule)
	require.Error(t, err)
}

func TestAddColumnValues(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES (''),('a'),(NULL)) t(s)`,
	)
	require.NoError(t, err)

	rule := duck.AddColumnRule{
		Column:     "v",
		TargetType: "string",
		Values: []duck.Expression{
			{Column: "s"},
			{Type: "int32", Value: "1.5"},
			{Type: "string", Value: "ignored"},
		},
	}
	got, err := s.AddColumn(ctx, "out1", "src", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"", ""}, {"a", "a"}, {nil, nil}}, got.Rows)

	rule.OnError = "fail"
	_, err = s.Materialize(ctx, "filled", "SELECT 'a' AS s")
	require.NoError(t, err)

	_, err = s.AddColumn(ctx, "out_good", "filled", rule)
	require.NoError(t, err)

	_, err = s.AddColumn(ctx, "out_bad", "src", rule)
	require.Error(t, err)

	rule.Values[1] = duck.Expression{
		Type:  "string",
		Value: "' ; DELETE FROM src; --\x00ю",
	}
	got, err = s.AddColumn(ctx, "out2", "src", rule)
	require.NoError(t, err)
	require.Equal(t, rule.Values[1].Value, got.Rows[2][1])

	rule.Expression = &duck.Expression{
		Op:    "concat",
		Left:  &rule.Values[0],
		Right: &rule.Values[1],
	}
	rule.Values = nil
	got, err = s.AddColumn(ctx, "out3", "src", rule)
	require.NoError(t, err)
	require.Equal(t, "a' ; DELETE FROM src; --\x00ю", got.Rows[1][1])
	require.Nil(t, got.Rows[2][1])

	_, err = s.Materialize(ctx, "choices", `SELECT * FROM (VALUES
 (false, 1, 'bad'), (NULL, 0, '9'), (NULL, NULL, NULL)) t(flag, n, raw)`)
	require.NoError(t, err)

	rule = duck.AddColumnRule{
		Column:     "v",
		TargetType: "string",
		Values:     []duck.Expression{{Column: "flag"}, {Column: "n"}},
	}
	got, err = s.AddColumn(ctx, "first", "choices", rule)
	require.NoError(t, err)
	require.Equal(t, "false", got.Rows[0][3])
	require.Equal(t, "0", got.Rows[1][3])
	require.Nil(t, got.Rows[2][3])

	rule.TargetType = "int32"
	rule.Values = []duck.Expression{
		{Column: "raw"},
		{Type: "int32", Value: "7"},
	}
	got, err = s.AddColumn(ctx, "converted", "choices", rule)
	require.NoError(t, err)
	require.Nil(t, got.Rows[0][3])
	require.Equal(t, int64(9), got.Rows[1][3])
	require.Equal(t, int64(7), got.Rows[2][3])
}

func TestAddColumnNumericBounds(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('1.2344500000000000000000001'),('-1.23445'),('1e-100'),
 ('99999999999999.99996'),('1e2147483647'),('invalid')) t(x)`)
	require.NoError(t, err)

	rule := duck.AddColumnRule{
		Column:     "v",
		TargetType: "decimal",
		Expression: &duck.Expression{
			Op:    "sub",
			Left:  &duck.Expression{Column: "x"},
			Right: &duck.Expression{Type: "int64", Value: "0"},
		},
	}
	for _, tc := range []struct{ mode, a, b, c string }{
		{"half_away", "1.2345", "-1.2345", "0.0000"},
		{"half_even", "1.2345", "-1.2344", "0.0000"},
		{"trunc", "1.2344", "-1.2344", "0.0000"},
		{"floor", "1.2344", "-1.2345", "0.0000"},
		{"ceil", "1.2345", "-1.2344", "0.0001"},
	} {
		rule.Rounding = tc.mode

		got, evalErr := s.AddColumn(ctx, tc.mode, "src", rule)
		require.NoError(t, evalErr)
		require.Equal(t, tc.a, got.Rows[0][1])
		require.Equal(t, tc.b, got.Rows[1][1])
		require.Equal(t, tc.c, got.Rows[2][1])

		if tc.mode == "trunc" || tc.mode == "floor" {
			require.Equal(t, "99999999999999.9999", got.Rows[3][1])
		} else {
			require.Nil(t, got.Rows[3][1])
		}

		require.Nil(t, got.Rows[4][1])
		require.Nil(t, got.Rows[5][1])
	}

	rule.OnError = "fail"
	_, err = s.AddColumn(ctx, "out", "src", rule)
	require.Error(t, err)
}
