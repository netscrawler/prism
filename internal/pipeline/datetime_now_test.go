package pipeline_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.16.9 № 037.
func TestDateTimeNow(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.dt.now",
		`{"table":"orders","column":"loaded_at"}`,
	)

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"orders",
		"SELECT * FROM (VALUES (7),(7),(NULL)) t(id)",
	)
	snap.DSL.Nodes[2] = dsl.Node{
		ID: "again", Component: "xf.dt.now", Inputs: []string{"fields"},
		Properties: []byte(`{"table":"result","column":"second_stamp"}`),
	}
	snap.DSL.Nodes[3] = sink("next")
	snap.DSL.Nodes = append(snap.DSL.Nodes, sqlNode(
		"next",
		"",
		"SELECT *, typeof(id), typeof(loaded_at), typeof(second_stamp) FROM again",
		"again",
	))
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	snap.RunTime = time.Date(
		2026,
		12,
		30,
		1,
		15,
		0,
		123456789,
		time.FixedZone("MSK", 3*3600),
	)
	for range 2 {
		want := snap.RunTime.UTC().Truncate(time.Microsecond)
		preview, err := r.Preview(t.Context(), snap, "again")
		require.NoError(t, err)

		run, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := run.Nodes["again"].Tables["again"]
		require.Equal(t, []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "loaded_at", Type: table.DateTime},
			{Name: "second_stamp", Type: table.DateTime},
		}, out.Columns)
		require.Equal(
			t,
			[][]any{
				{int64(7), want, want},
				{int64(7), want, want},
				{nil, want, want},
			},
			out.Rows,
		)
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			[]any{int64(7), want, want, "INTEGER", "TIMESTAMP", "TIMESTAMP"},
			run.FinalTables["next"].Rows[0],
		)

		snap.RunTime = snap.RunTime.Add(time.Microsecond)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Run(ctx, snap)
	require.ErrorIs(t, err, context.Canceled)
}

func TestDateTimeNowEmpty(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.dt.now",
		`{"table":"orders","column":"loaded_at"}`,
	)
	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}
	r := fieldRunner(t, input)
	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.Empty(t, preview.Tables[1].Rows)
	require.Equal(
		t,
		[]table.Column{
			input.Columns[0],
			{Name: "loaded_at", Type: table.DateTime},
		},
		preview.Tables[1].Columns,
	)

	input.Columns[0].Name = "LOADED_AT"
	_, err = r.Preview(t.Context(), snap, "fields")
	require.ErrorContains(t, err, "duplicate_field")

	_, err = r.Run(t.Context(), snap)
	require.ErrorContains(t, err, "duplicate_field")
}

func TestDateTimeNowLuaWithoutColumns(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.dt.now",
		`{"table":"orders","column":"loaded_at"}`,
	)

	snap.DSL.Nodes[0] = dsl.Node{
		ID: "src", Component: "xf.lua", Inputs: []string{"seed"},
		Properties: []byte(`{"script":"return {orders={{},{}}}"}`),
	}
	snap.DSL.Nodes = append(
		snap.DSL.Nodes,
		sqlNode("seed", "", "SELECT 1 AS id"),
	)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	snap.RunTime = time.Unix(0, 0).UTC()

	r := runner(t, pipeline.Config{}, nil)
	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	out := run.FinalTables["next"]
	require.Equal(
		t,
		[]table.Column{{Name: "loaded_at", Type: table.DateTime}},
		out.Columns,
	)
	require.Equal(t, [][]any{{snap.RunTime}, {snap.RunTime}}, out.Rows)
}
