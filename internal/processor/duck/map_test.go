package duck_test

import (
	"context"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.07 № 037.
func TestMapFields(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input := func(name, query string) duck.SetInput {
		data, inputErr := s.Materialize(ctx, name, query)
		require.NoError(t, inputErr)

		return duck.SetInput{Source: name, Table: data}
	}
	main := input(
		"a",
		`SELECT id AS __prism_position, 99999999999999.1234::DECIMAL(18,4) AS "x""y" FROM (VALUES (2),(1)) t(id)`,
	)
	rule := duck.MapRule{
		MainTable: "a",
		Fields: []duck.MapField{
			{Table: "a", Field: `x"y`, Name: `a"b`},
			{Table: "a", Field: "__prism_position", Name: "id"},
		},
	}
	sources := make([]duck.SetInput, 1, 4)

	sources[0] = main

	projected, err := s.Map(ctx, "projected", sources, rule)
	require.NoError(t, err)

	const key = "99999999999999.1234"

	require.Equal(t, [][]any{{key, int64(2)}, {key, int64(1)}}, projected.Rows)

	keys := []duck.JoinKey{
		{Left: "__prism_position", Right: "id"},
		{Left: `x"y`, Right: "n"},
	}

	const lookup = `SELECT id, n::DECIMAL(18,4) AS n FROM (VALUES (1,99999999999999.1235),(2,99999999999999.1234)) t(id,n)`

	for _, alias := range []string{"b", "c", "d"} {
		sources = append(sources, input(alias, lookup))
		rule.Lookups = append(rule.Lookups, duck.MapLookup{
			Table: alias, Keys: keys,
		})
		rule.Fields = append(
			rule.Fields,
			duck.MapField{Table: alias, Field: "id", Name: alias},
		)
	}

	out, err := s.Map(ctx, "mapped", sources, rule)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{
			{key, int64(2), int64(2), int64(2), int64(2)},
			{key, int64(1), nil, nil, nil},
		},
		out.Rows,
	)

	next, err := s.Materialize(
		ctx,
		"check_types",
		`SELECT typeof("a""b"),"a""b"::VARCHAR FROM mapped LIMIT 1`,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"DECIMAL(18,4)", key}}, next.Rows)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Map(cancelled, "cancelled", sources, rule)
	require.ErrorIs(t, err, context.Canceled)

	for _, field := range []duck.MapField{
		{Table: "a", Field: "__prism_position", Name: "ID"},
		{Table: "other", Field: "id", Name: "value"},
		{Table: "a", Field: "__PRISM_POSITION", Name: "value"},
	} {
		invalid := rule

		invalid.Fields = append(invalid.Fields, field)
		_, err = s.Map(ctx, "bad", sources, invalid)
		require.Error(t, err)
	}
}
