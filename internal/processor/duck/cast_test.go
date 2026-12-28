package duck_test

import (
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.02.1 № 037. Не теряем разряды при чтении в Go и следующем запросе.
func TestCastExact(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('99999999999999.12345','9223372036854775807.49'),
 ('-0.00005','-9223372036854775808.5'),
 ('99999999999999.99995','1e2147483647'),
 ('1.2344499999999999999999999999999999999999',NULL)) t("a""b", n)`)
	require.NoError(t, err)

	rules := []duck.CastRule{
		{Column: `a"b`, TargetType: "decimal"},
		{Column: "n", TargetType: "int64"},
	}
	got, err := s.Cast(ctx, "output", "src", rules)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{
			{"99999999999999.1235", int64(9223372036854775807)},
			{"-0.0001", nil},
			{nil, nil},
			{"1.2344", nil},
		},
		got.Rows,
	)

	next, err := s.Materialize(
		ctx,
		"next",
		`SELECT DISTINCT typeof("a""b"), typeof(n) FROM output`,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(18,4)", "BIGINT"}}, next.Rows)

	rules[1].OnError = "fail"
	_, err = s.Cast(ctx, "failed", "src", rules)
	require.Error(t, err)
}

func TestCastDecimalModes(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES ('-2.12345'),('2.12345'),('2.12355'),(NULL)) t(n)`,
	)
	require.NoError(t, err)

	for _, tc := range []struct{ mode, negative, positive, odd string }{
		{"half_away", "-2.1235", "2.1235", "2.1236"},
		{"half_even", "-2.1234", "2.1234", "2.1236"},
		{"trunc", "-2.1234", "2.1234", "2.1235"},
		{"floor", "-2.1235", "2.1234", "2.1235"},
		{"ceil", "-2.1234", "2.1235", "2.1236"},
	} {
		got, err := s.Cast(
			ctx,
			tc.mode,
			"src",
			[]duck.CastRule{
				{Column: "n", TargetType: "decimal", Rounding: tc.mode},
			},
		)
		require.NoError(t, err)
		require.Equal(
			t,
			[][]any{{tc.negative}, {tc.positive}, {tc.odd}, {nil}},
			got.Rows,
			tc.mode,
		)
	}
}

func TestCastNonFinite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT '1e100' a,'NaN' b,'infinity' c`)
	require.NoError(t, err)

	rules := []duck.CastRule{
		{Column: "a", TargetType: "float32"},
		{Column: "b", TargetType: "float64"},
		{Column: "c", TargetType: "date"},
	}
	got, err := s.Cast(ctx, "output", "src", rules)
	require.NoError(t, err)
	require.Equal(t, [][]any{{nil, nil, nil}}, got.Rows)

	rules[1].OnError = "fail"
	_, err = s.Cast(ctx, "strict", "src", rules)
	require.Error(t, err)
}

func TestCastMisplacedSign(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT * FROM (VALUES ('.-5'),('.+5'),('-.5')) t(n)`,
	)
	require.NoError(t, err)

	rules := []duck.CastRule{{Column: "n", TargetType: "decimal"}}
	got, err := s.Cast(ctx, "output", "src", rules)
	require.NoError(t, err)
	require.Equal(t, [][]any{{nil}, {nil}, {"-0.5000"}}, got.Rows)

	rules[0].OnError = "fail"
	_, err = s.Cast(ctx, "strict", "src", rules)
	require.Error(t, err)
}
