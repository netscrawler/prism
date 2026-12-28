package duck_test

import (
	"context"
	"testing"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

func TestSetColumns(t *testing.T) {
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
	a := input("a", "SELECT 9 AS src, 2 AS pos")
	b := input("b", "SELECT 2 AS pos, 9 AS SRC")
	pair := []duck.SetInput{a, b}
	common, err := s.SetOperation(ctx, "common", "intersect", "name", pair)
	require.NoError(t, err)
	require.Equal(t, a.Table, common)

	positional, err := s.SetOperation(
		ctx,
		"positional",
		"intersect",
		"position",
		pair,
	)
	require.NoError(t, err)
	require.Empty(t, positional.Rows)
	require.Equal(t, a.Table.Columns, positional.Columns)

	all, err := s.SetOperation(ctx, "combined", "unionall", "position", pair)
	require.NoError(t, err)
	require.Equal(t, [][]any{a.Table.Rows[0], b.Table.Rows[0]}, all.Rows)

	partial := []duck.SetInput{
		input("wide", "SELECT 2 AS x, NULL::INTEGER AS y"),
		input("short", "SELECT 2 AS x"),
	}
	padded, err := s.SetOperation(ctx, "padded", "intersect", "name", partial)
	require.NoError(t, err)
	require.Equal(t, partial[0].Table, padded)

	c := input("c", `SELECT 99999999999999.1234::DECIMAL(18,4) AS "a""b"`)
	extended := []duck.SetInput{a, c}
	merged, err := s.SetOperation(ctx, "merged", "union", "name", extended)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(9), int64(2), nil}, {nil, nil, "99999999999999.1234"}},
		merged.Rows,
	)

	types, err := s.Materialize(
		ctx,
		"types",
		`SELECT typeof("a""b") FROM merged LIMIT 1`,
	)
	require.NoError(t, err)
	require.Equal(t, "DECIMAL(18,4)", types.Rows[0][0])

	for _, op := range []string{"intersect", "except"} {
		_, err = s.SetOperation(ctx, "extra", op, "name", extended)
		require.Error(t, err)
	}

	_, err = s.SetOperation(ctx, "narrow", "union", "position", extended)
	require.Error(t, err)

	lists := []duck.SetInput{
		input("list1", "SELECT [1] AS vals"),
		input("list2", "SELECT [2] AS vals"),
	}

	_, err = s.SetOperation(ctx, "lists", "unionall", "name", lists)
	require.Error(t, err)

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.SetOperation(canceled, "abort", "union", "name", pair)
	require.ErrorIs(t, err, context.Canceled)

	b.Table.Columns = []table.Column{{Name: "src"}, {Name: "SRC"}}
	_, err = s.SetOperation(ctx, "ambiguous", "union", "name", pair)
	require.Error(t, err)
}
