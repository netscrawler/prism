package duck_test

import (
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.03.2 № 037.
func TestDistinctPrecision(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT id AS __prism_position, amount::DECIMAL(18,4) AS "a""b",
 make_timestamp_ns(id) AS stamp
 FROM (VALUES (1,99999999999999.1235),(2,99999999999999.1234),(3,99999999999999.1234)) t(id,amount)`,
	)
	require.NoError(t, err)

	out, err := s.Distinct(ctx, "picked", "src", input, duck.DistinctRule{
		Columns: []string{`a"b`}, OrderBy: []string{"stamp"},
	})
	require.NoError(t, err)
	require.Equal(t, input.Columns, out.Columns)
	require.Equal(t, [][]any{input.Rows[1], input.Rows[0]}, out.Rows)

	result, err := s.Materialize(
		ctx,
		"check_rows",
		`SELECT __prism_position,"a""b"::VARCHAR,epoch_ns(stamp) FROM picked`,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{int64(2), "99999999999999.1234", int64(2)},
		{int64(1), "99999999999999.1235", int64(1)},
	}, result.Rows)

	empty, err := s.Materialize(
		ctx,
		"empty_rows",
		"SELECT [1] items WHERE false",
	)
	require.NoError(t, err)

	_, err = s.Distinct(ctx, "bad", "empty_rows", empty, duck.DistinctRule{})
	require.Error(t, err)
}

// @D11.03.2 № 037. Следующий SQL различает даже равные при сортировке значения.
func TestDistinctPhysicalTies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	for _, direction := range []string{"asc", "desc"} {
		src := "src_" + direction
		input, err := s.Materialize(
			ctx,
			src,
			`SELECT k,ival,f::FLOAT f,d::DOUBLE d FROM (VALUES
 (1,1,INTERVAL '1 month','0','0'),(2,1,INTERVAL '30 days','0','0'),
 (3,2,NULL,'-0','0'),(4,2,NULL,'0','0'),
 (5,3,NULL,'0','-0'),(6,3,NULL,'0','0'))
 t(id,k,ival,f,d) ORDER BY id `+direction,
		)
		require.NoError(t, err)

		for mode, rule := range map[string]duck.DistinctRule{
			"full":     {},
			"key":      {Columns: []string{"k"}},
			"priority": {Columns: []string{"k"}, OrderBy: []string{"ival"}},
		} {
			picked := "picked_" + direction + mode

			_, err = s.Distinct(ctx, picked, src, input, rule)
			require.NoError(t, err)

			result, err := s.Materialize(
				ctx,
				"check_"+direction+mode,
				"SELECT k,ival::VARCHAR,signbit(f),signbit(d) FROM "+picked,
			)
			require.NoError(t, err)
			require.Equal(t, [][]any{
				{int64(1), "1 month", false, false},
				{int64(2), nil, false, false},
				{int64(3), nil, false, false},
			}, result.Rows)
		}
	}
}
