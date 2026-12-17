package pipeline_test

import (
	"testing"

	"support_bot/internal/dsl"
	"support_bot/internal/params"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestParameterOptionsPrunesOtherBranchesAndLimitsDistinctValues(
	t *testing.T,
) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	selected := sqlNode(
		"select_values",
		"values_out",
		`SELECT val, val AS unused FROM "raw"`,
		"raw",
	)
	before := sqlNode(
		"raw",
		"raw",
		`SELECT idx % 5000 AS val FROM range(10000, 0, -1) AS rows(idx)`,
	)
	snapshot := pipeline.Snapshot{
		OptionsParam: "item",
		DSL: dsl.Report{
			Evaluation: "must not evaluate",
			Parameters: []params.Decl{
				{
					Name: "item",
					Type: params.TypeInteger,
					OptionsFrom: &params.OptionsFrom{
						Node:  selected.ID,
						Table: "values_out",
						Field: "val",
					},
				},
			},
			Nodes: []dsl.Node{
				before,
				selected,
				sqlNode("unused", "", "invalid SQL"),
				sink(selected.ID),
			},
		},
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.Len(t, result.Options, 1000)
	require.Equal(t, int64(0), result.Options[0])
	require.Equal(t, int64(999), result.Options[999])
	require.Equal(t, pipeline.Succeeded, result.Nodes["raw"].Status)
	require.Equal(t, pipeline.Pruned, result.Nodes["unused"].Status)
	require.Empty(t, result.Artifacts)
}

func TestParameterOptionsReadsOnlySelectedLuaTable(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snapshot := pipeline.Snapshot{
		OptionsParam: "item",
		Scripts: map[string]string{
			"split": `return {picked = {{choice = 10}, {choice = 2}, {choice = 10}},
				ignored = {{choice = 1}}}`,
		},
		DSL: dsl.Report{
			Parameters: []params.Decl{
				{
					Name: "item",
					Type: params.TypeInteger,
					OptionsFrom: &params.OptionsFrom{
						Node:  "lua",
						Table: "picked",
						Field: "choice",
					},
				},
			},
			Nodes: []dsl.Node{
				{
					ID:        "lua",
					Component: "xf.lua",
					Properties: []byte(
						`{"script_name":"split","outputs":[{"name":"picked"},{"name":"ignored"}]}`,
					),
				},
			},
		},
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.Equal(t, []any{int64(2), int64(10)}, result.Options)
}

func TestParameterOptionsDeduplicatesNumericProjection(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snapshot := pipeline.Snapshot{
		OptionsParam: "item",
		DSL: dsl.Report{
			Parameters: []params.Decl{{
				Name: "item", Type: params.TypeNumber,
				OptionsFrom: &params.OptionsFrom{Node: "sql", Field: "item"},
			}},
			Nodes: []dsl.Node{sqlNode("sql", "", `
				SELECT value::DECIMAL(20,0) AS item
				FROM (VALUES (9007199254740992), (9007199254740993), (9007199254740994)) AS data(value)
			`)},
		},
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.Equal(
		t,
		[]any{float64(9007199254740992), float64(9007199254740994)},
		result.Options,
	)
}
