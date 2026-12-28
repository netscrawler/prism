package pipeline_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.08.2 № 037.
func TestSurrogateKey(t *testing.T) {
	t.Parallel()

	hash := func(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

	const query = `SELECT * FROM (VALUES (10,'b'),(2,'z'),(NULL,'b'),(2,'z'),(2,'a')) t("i""d",b)`

	for _, tc := range []struct {
		mode, typ string
		kind      table.Type
		keys      []any
	}{
		{"sequence", "BIGINT", table.Integer, []any{int64(4), int64(2), int64(5), int64(3), int64(1)}},
		{"hash", "VARCHAR", table.String, []any{hash(`["10","b"]`), hash(`["2","z"]`), hash(`[null,"b"]`), hash(`["2","z"]`), hash(`["2","a"]`)}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()

			snap := fieldSnapshot(
				"xf.surrogatekey",
				`{"table":"orders","column":"__prism_position","fields":["i\"d","b"],"mode":"`+tc.mode+`"}`,
			)

			snap.DSL.Nodes[0] = sqlNode("src", "orders", query)
			snap.DSL.Nodes[2] = sqlNode(
				"next",
				"",
				`SELECT *, typeof("i""d"), typeof(__prism_position) FROM result`,
				"fields",
			)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			r := runner(t, pipeline.Config{}, nil)
			preview, err := r.Preview(t.Context(), snap, "fields")
			require.NoError(t, err)

			run, err := r.Run(t.Context(), snap)
			require.NoError(t, err)

			out := run.Nodes["fields"].Tables["result"]
			require.Equal(t, out.Rows, preview.Tables[1].Rows)
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Equal(
				t,
				table.Column{Name: "__prism_position", Type: tc.kind},
				out.Columns[2],
			)
			require.Len(t, out.Rows, len(tc.keys))

			for i, key := range tc.keys {
				original := run.Nodes["src"].Tables["orders"].Rows[i]
				require.Equal(
					t,
					slices.Concat(original, []any{key, "INTEGER", tc.typ}),
					run.FinalTables["next"].Rows[i],
				)
			}

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			_, err = r.Run(ctx, snap)
			require.ErrorIs(t, err, context.Canceled)
		})
	}
}

func TestSurrogateKeyHash(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{
			{Name: "a", Type: table.String},
			{Name: "b", Type: table.String},
		},
		Rows: [][]any{
			{"a||b", "c"},
			{"a", "b||c"},
			{nil, ""},
			{"", nil},
			{"", ""},
		},
	}
	snap := fieldSnapshot(
		"xf.surrogatekey",
		`{"table":"orders","column":"k","fields":["a","b"]}`,
	)
	r := fieldRunner(t, input)
	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	rows := run.FinalTables["next"].Rows
	hashes := map[any]bool{}

	for _, row := range rows {
		hashes[row[2]] = true
	}

	require.Len(t, hashes, len(input.Rows))
	slices.Reverse(input.Rows)

	rerun, err := r.Run(t.Context(), snap)
	require.NoError(t, err)
	slices.Reverse(rows)
	require.Equal(t, rows, rerun.FinalTables["next"].Rows)
}

func TestSurrogateKeyEmpty(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}
	r := fieldRunner(t, input)

	for mode, kind := range map[string]table.Type{"hash": table.String, "sequence": table.Integer} {
		input.Columns[0].Name = "id"

		snap := fieldSnapshot(
			"xf.surrogatekey",
			`{"table":"orders","column":"sk","fields":["id"],"mode":"`+mode+`"}`,
		)
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.Empty(t, preview.Tables[1].Rows)
		require.Equal(
			t,
			table.Column{Name: "sk", Type: kind},
			preview.Tables[1].Columns[1],
		)

		for field, code := range map[string]string{"ID": "field_not_found", "SK": "duplicate_field"} {
			input.Columns[0].Name = field
			_, err = r.Preview(t.Context(), snap, "fields")
			require.ErrorContains(t, err, code)

			_, err = r.Run(t.Context(), snap)
			require.ErrorContains(t, err, code)
		}
	}
}

func TestSurrogateKeyPrecision(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "d", Type: table.Duration},
		},
		Rows: [][]any{{int64(1), time.Nanosecond}},
	}
	r := fieldRunner(t, input)
	snap := fieldSnapshot(
		"xf.surrogatekey",
		`{"table":"orders","column":"sk","fields":["id"]}`,
	)
	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(
		t,
		time.Nanosecond,
		run.Nodes["fields"].Tables["result"].Rows[0][1],
	)

	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"sk","fields":["d"]}`,
	)
	_, err = r.Run(t.Context(), snap)
	require.ErrorContains(t, err, "surrogate_key_failed")
}
