package duck_test

import (
	"strconv"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.02.3 № 037.
func TestCompareColumns(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	for i, tc := range []struct {
		left, op, right string
		want            any
	}{
		{"99999999999999.1235::DECIMAL(18,4)", "gt", "99999999999999.1234::DECIMAL(18,4)", true},
		{"99999999999999999999999999999999999999::DECIMAL(38,0)", "ge", "1.0001::DECIMAL(38,4)", true},
		{"9007199254740992::HUGEINT", "lt", "9007199254740992.0001::DECIMAL(38,4)", true},
		{"-0.1234::DECIMAL(18,4)", "lt", "-0.123::DECIMAL(18,3)", true},
		{"0::BIGINT", "eq", "0.0000::DECIMAL(18,4)", true},
		{"1::SMALLINT", "ge", "1::INTEGER", true},
		{"NULL::INTEGER", "eq", "1.0000::DECIMAL(18,4)", nil},
		{"-1::HUGEINT", "neq", "1::UHUGEINT", true},
		{"1::FLOAT", "", "1::DOUBLE", true},
		{"'A'", "eq", "'a'", false},
		{"true", "neq", "false", true},
		{"DATE '2000-01-01'", "le", "DATE '2000-01-01'", true},
		{"TIMESTAMPTZ '2000-01-01 03:00:00+03'", "", "TIMESTAMPTZ '2000-01-01 00:00:00+00'", true},
		{"INTERVAL 1 SECOND", "lt", "INTERVAL 1 MINUTE", true},
	} {
		id := strconv.Itoa(i)

		_, err = s.Materialize(
			ctx,
			"src"+id,
			`SELECT `+tc.left+` AS "a""b", `+tc.right+` AS "select"`,
		)
		require.NoError(t, err)

		got, err := s.AddColumn(
			ctx,
			"out"+id,
			"src"+id,
			duck.AddColumnRule{
				Column: `x"y`,
				Left:   `a"b`,
				Right:  "select",
				Op:     tc.op,
			},
		)
		require.NoError(t, err)
		require.Equal(t, tc.want, got.Rows[0][2], "%+v", tc)
	}
}

func TestIncompatibleComparison(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"src",
		`SELECT 1 a, 1::DOUBLE b, '1' c, [1] d, '{}'::JSON e, 1.0 f, [1.0] g WHERE false`,
	)
	require.NoError(t, err)

	for _, tc := range []struct{ left, op, right string }{
		{"a", "eq", "b"},
		{"a", "eq", "c"},
		{"d", "eq", "d"},
		{"e", "eq", "e"},
		{"g", "eq", "g"},
		{"f", "eq", "b"},
		{"f", "eq", "c"},
		{"a", "= 1 OR a =", "a"},
	} {
		_, err = s.AddColumn(
			ctx,
			"out",
			"src",
			duck.AddColumnRule{
				Column: "ok",
				Left:   tc.left,
				Right:  tc.right,
				Op:     tc.op,
			},
		)
		require.Error(t, err, "%+v", tc)
	}
}
