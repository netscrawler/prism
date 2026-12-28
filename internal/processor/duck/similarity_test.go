package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.15.2 № 037.
func TestSimilarity(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('а','б'),('😀','😁'),('аб','ба'),('ааб','а'),('CA','ABC'),
 ('é','é'),('Ё','ё'),('','🐈'),('',''),('кот','кот'),('x',NULL),(NULL,'x'),
 ('MARTHA','MARHTA'),('abcdef','abcdeg'),('aXY','a12')
 ) t("a""x",b)`)
	require.NoError(t, err)

	for _, tc := range []struct {
		algorithm, typ string
		scores         []float64
	}{
		{"levenshtein", "BIGINT", []float64{1, 1, 2, 2, 3, 2, 1, 1, 0, 0}},
		{"damerau_levenshtein", "BIGINT", []float64{1, 1, 1, 2, 2, 2, 1, 1, 0, 0}},
		{"jaccard", "DOUBLE", []float64{0, 0, 1, .5, 2.0 / 3, 0, 0, 0, 1, 1}},
		{"jaro_winkler", "DOUBLE", []float64{0, 0, 0, .8, 0, 0, 0, 0, 1, 1}},
	} {
		rule := duck.SimilarityRule{
			LeftColumn:   `a"x`,
			RightColumn:  "b",
			Algorithm:    tc.algorithm,
			OutputColumn: `s"core`,
		}
		out, runErr := s.Similarity(ctx, tc.algorithm, "src", rule)
		require.NoError(t, runErr)
		require.Equal(t, rule.OutputColumn, out.Columns[2].Name)

		for i, want := range tc.scores {
			require.InDelta(
				t,
				want,
				out.Rows[i][2],
				1e-10,
				"%s %d",
				tc.algorithm,
				i,
			)
		}

		require.Nil(t, out.Rows[10][2])
		require.Nil(t, out.Rows[11][2])

		if tc.algorithm == "jaro_winkler" {
			require.InDelta(t, .961111111111, out.Rows[12][2], 1e-10)
			require.InDelta(t, .933333333333, out.Rows[13][2], 1e-10)
			require.InDelta(t, 5.0/9, out.Rows[14][2], 1e-10)
		}

		types, typeErr := s.Materialize(
			ctx,
			tc.algorithm+"_types",
			`SELECT typeof("s""core") FROM `+tc.algorithm+` LIMIT 1`,
		)
		require.NoError(t, typeErr)
		require.Equal(t, tc.typ, types.Rows[0][0])
	}
}

// @D11.15.2 № 037.
func TestSimilarityBounds(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"valid",
		`SELECT repeat('🐈',1024) a, repeat('я',1024) b`,
	)
	require.NoError(t, err)

	_, err = s.Materialize(
		ctx,
		"bad",
		`SELECT 'a' a, 'b' b UNION ALL SELECT repeat('🐈',1025),NULL`,
	)
	require.NoError(t, err)

	_, err = s.Materialize(ctx, "wrong", `SELECT 42 a, 'b' b WHERE false`)
	require.NoError(t, err)

	rule := duck.SimilarityRule{LeftColumn: "a", RightColumn: "b"}
	for _, source := range []string{"bad", "wrong"} {
		for range 2 {
			out, runErr := s.Similarity(ctx, "scores", source, rule)
			require.Error(t, runErr)
			require.NotContains(t, runErr.Error(), "🐈")
			require.Nil(t, out)

			rule.LeftColumn, rule.RightColumn = rule.RightColumn, rule.LeftColumn
		}
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Similarity(cancelled, "scores", "valid", rule)
	require.ErrorIs(t, err, context.Canceled)

	out, err := s.Similarity(ctx, "scores", "valid", rule)
	require.NoError(t, err)
	require.Equal(t, "a_b_levenshtein_score", out.Columns[2].Name)
	require.Equal(t, int64(1024), out.Rows[0][2])
}
