package pipeline_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func fieldRunner(t *testing.T, input *table.Table) *pipeline.Runner {
	t.Helper()

	return runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return input, nil
			},
		),
	})
}

func fieldSnapshot(component, props string) pipeline.Snapshot {
	return pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		httpSource("src", "orders"),
		{
			ID:         "fields",
			Component:  component,
			Inputs:     []string{"src"},
			Properties: []byte(props),
			Output:     "result",
		},
		sqlNode("next", "", "SELECT * FROM result", "fields"),
		sink("next"),
	}}}
}

// @D11.01.1 @D11.01.2 №037.
func TestFieldLists(t *testing.T) {
	t.Parallel()

	id := table.Column{Name: "id", Type: table.Integer}
	region := table.Column{Name: "region", Type: table.String}
	amount := table.Column{Name: "amount", Type: table.Number}
	paid := table.Column{Name: "paid", Type: table.Boolean}

	const (
		selection = `{"table":"orders","fields":["paid","id"]}`
		rename    = `{"table":"orders","mapping":[{"from":"id","to":"order_id"},{"from":"amount","to":"total"}]}`
		swap      = `{"table":"orders","mapping":[{"from":"region","to":"id"},{"from":"id","to":"region"}]}`
	)

	rows := [][]any{
		{int64(7), "Север", 10.25, true},
		{int64(8), "Юг", nil, false},
	}

	for _, tc := range []struct {
		component, props string
		columns          []table.Column
		rows             [][]any
	}{
		{"xf.project", selection, []table.Column{paid, id}, [][]any{{true, int64(7)}, {false, int64(8)}}},
		{"xf.dropcol", selection, []table.Column{region, amount}, [][]any{{"Север", 10.25}, {"Юг", nil}}},
		{"xf.reorder", selection, []table.Column{paid, id, region, amount}, [][]any{{true, int64(7), "Север", 10.25}, {false, int64(8), "Юг", nil}}},
		{"xf.rename", rename, []table.Column{{Name: "order_id", Type: table.Integer}, region, {Name: "total", Type: table.Number}, paid}, rows},
		{"xf.rename", swap, []table.Column{{Name: "region", Type: table.Integer}, {Name: "id", Type: table.String}, amount, paid}, rows},
	} {
		t.Run(tc.component, func(t *testing.T) {
			t.Parallel()

			snap := fieldSnapshot(tc.component, tc.props)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			for _, empty := range []bool{false, true} {
				orders := func() *table.Table {
					data := &table.Table{
						Columns: []table.Column{id, region, amount, paid},
					}
					if !empty {
						data.Rows = [][]any{
							{int64(7), "Север", 10.25, true},
							{int64(8), "Юг", nil, false},
						}
					}

					return data
				}
				rows := tc.rows

				if empty {
					rows = [][]any{}
				}

				input := orders()
				r := fieldRunner(t, input)
				preview, err := r.Preview(t.Context(), snap, "fields")
				require.NoError(t, err)
				require.Len(t, preview.Tables, 2)
				require.Equal(
					t,
					pipeline.TablePreview{
						Name:     "result",
						Columns:  tc.columns,
						Rows:     rows,
						RowCount: len(rows),
					},
					preview.Tables[1],
				)

				result, err := r.Run(t.Context(), snap)
				require.NoError(t, err)

				output := result.Nodes["fields"].Tables["result"]
				require.Equal(
					t,
					&table.Table{Columns: tc.columns, Rows: rows},
					output,
				)
				require.Equal(t, tc.columns, result.FinalTables["next"].Columns)
				require.ElementsMatch(t, rows, result.FinalTables["next"].Rows)

				output.Columns[0].Name = "changed"
				if !empty {
					output.Rows[0][0] = nil
				}

				require.Equal(t, orders(), input)
			}
		})
	}
}

func TestFieldListFailures(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.String}},
		Rows:    [][]any{{"sensitive"}},
	}

	large := &table.Table{
		Columns: input.Columns,
		Rows:    [][]any{{"sensitive"}, {strings.Repeat("a", 1025)}},
	}

	const selectID = `{"table":"orders","fields":["id"]}`

	minDate := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Date}},
		Rows:    [][]any{{time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)}},
	}

	for _, tc := range []struct {
		data                   *table.Table
		component, props, code string
	}{
		{&table.Table{Columns: input.Columns}, "xf.num.bucketize", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.bucketize", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.num.bucketize", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.num.sqrt", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.sqrt", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.num.sqrt", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.num.power", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.power", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.num.power", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.num.log", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.log", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.num.log", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.num.abs", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.abs", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.num.abs", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.num.mod", `{"table":"orders","column":"id","divisor":"2"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.mod", `{"table":"orders","column":"id","divisor":"2","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.num.round", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.num.round", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.num.round", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.epoch", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.epoch", `{"table":"orders","column":"id","mode":"from"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.epoch", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{minDate, "xf.dt.tz", `{"table":"orders","column":"id","timezone":"Europe/Moscow"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.tz", `{"table":"orders","column":"id","timezone":"UTC"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.tz", `{"table":"orders","column":"ID","timezone":"UTC"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.tz", `{"table":"orders","column":"id","output_column":"ID","timezone":"UTC"}`, "duplicate_field"},
		{minDate, "xf.dt.bin", `{"table":"orders","column":"id","unit":"day","count":7}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.bin", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.bin", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.bin", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{minDate, "xf.dt.trunc", `{"table":"orders","column":"id","unit":"week"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.trunc", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.trunc", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.trunc", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.dt.add", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.add", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.add", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.dt.extract", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.extract", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.dt.format", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.format", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.dt.parse", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.dt.parse", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.dt.parse", `{"table":"orders","column":"id","format":"sensitive"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.dt.parse", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{input, "xf.text.tocolumns", `{"table":"Orders","column":"id","delimiter":" ","output_columns":"a,b"}`, "table_not_found"},
		{input, "xf.text.tocolumns", `{"table":"orders","column":"ID","delimiter":" ","output_columns":"a,b"}`, "field_not_found"},
		{input, "xf.text.tocolumns", `{"table":"orders","column":"id","delimiter":" ","output_columns":"sensitive\u0000"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.text.tocolumns", `{"table":"orders","column":"id","delimiter":" ","output_columns":"a, ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "a"}}}, "xf.text.tocolumns", `{"table":"orders","column":"id","delimiter":" ","output_columns":"id,A","drop_source":true}`, "duplicate_field"},
		{input, "xf.text.tocolumns", `{"table":"orders","column":"id","delimiter":" ","output_columns":"a,A"}`, "duplicate_field"},
		{input, "xf.regex.match", `{"table":"Orders","column":"id","pattern":"."}`, "table_not_found"},
		{input, "xf.regex.match", `{"table":"orders","column":"ID","pattern":"."}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.regex.match", `{"table":"orders","column":"id","pattern":".","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.regex.match", `{"table":"orders","column":"id","pattern":"."}`, "duplicate_field"},
		{input, "xf.regex.match", `{"table":"orders","column":"id","pattern":"(?<sensitive>A)"}`, "string_failed"},
		{input, "xf.regex.extract", `{"table":"Orders","column":"id","pattern":"."}`, "table_not_found"},
		{input, "xf.regex.extract", `{"table":"orders","column":"ID","pattern":"."}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.regex.extract", `{"table":"orders","column":"id","pattern":".","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.regex.extract", `{"table":"orders","column":"id","pattern":"."}`, "duplicate_field"},
		{input, "xf.regex.extract", `{"table":"orders","column":"id","pattern":"(?<sensitive>A)"}`, "string_failed"},
		{input, "xf.regex", `{"table":"Orders","column":"id","pattern":"."}`, "table_not_found"},
		{input, "xf.regex", `{"table":"orders","column":"ID","pattern":"."}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.regex", `{"table":"orders","column":"id","pattern":".","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.regex", `{"table":"orders","column":"id","pattern":"."}`, "duplicate_field"},
		{input, "xf.regex", `{"table":"orders","column":"id","pattern":"(?<sensitive>A)"}`, "string_failed"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{"sensitive"}, {strings.Repeat("a", 524289)}}}, "xf.regex", `{"table":"orders","column":"id","pattern":"(.+)","replacement":"\\1\\1"}`, "string_failed"},
		{input, "xf.text.replace", `{"table":"Orders","column":"id","search":"."}`, "table_not_found"},
		{input, "xf.text.replace", `{"table":"orders","column":"ID","search":"."}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.text.replace", `{"table":"orders","column":"id","search":".","output_column":"ID"}`, "duplicate_field"},
		{large, "xf.text.replace", `{"table":"orders","column":"id","search":"a","replacement":"` + strings.Repeat("b", 1024) + `"}`, "string_failed"},
		{input, "xf.text.match", `{"table":"Orders","column":"id","needle":"."}`, "table_not_found"},
		{input, "xf.text.match", `{"table":"orders","column":"ID","needle":"."}`, "field_not_found"},
		{input, "xf.text.match", `{"table":"orders","column":"id","needle":"sensitive","mode":"unknown"}`, "string_failed"},
		{&table.Table{Columns: input.Columns}, "xf.text.match", `{"table":"orders","column":"id","needle":".","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID_CONTAINS"}}}, "xf.text.match", `{"table":"orders","column":"id","needle":"."}`, "duplicate_field"},
		{input, "xf.dt.diff", `{"table":"orders","start_column":"ID","end_column":"id"}`, "field_not_found"},
		{input, "xf.dt.diff", `{"table":"orders","start_column":"id","end_column":"ID"}`, "field_not_found"},
		{&table.Table{Columns: input.Columns}, "xf.dt.diff", `{"table":"orders","start_column":"id","end_column":"id"}`, "string_failed"},
		{input, "xf.dt.diff", `{"table":"orders","start_column":"id","end_column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "DATE_DIFF", Type: table.Date}}}, "xf.dt.diff", `{"table":"orders","start_column":"DATE_DIFF","end_column":"DATE_DIFF"}`, "duplicate_field"},
		{input, "xf.text.similarity", `{"table":"Orders","left_column":"id","right_column":"id"}`, "table_not_found"},
		{input, "xf.text.similarity", `{"table":"orders","left_column":"ID","right_column":"id"}`, "field_not_found"},
		{input, "xf.text.similarity", `{"table":"orders","left_column":"id","right_column":"ID"}`, "field_not_found"},
		{large, "xf.text.similarity", `{"table":"orders","left_column":"id","right_column":"id"}`, "string_failed"},
		{&table.Table{Columns: []table.Column{{Name: "id", Type: table.Integer}}}, "xf.text.similarity", `{"table":"orders","left_column":"id","right_column":"id"}`, "string_failed"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.similarity", `{"table":"orders","left_column":"id","right_column":"id"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.text.similarity", `{"table":"orders","left_column":"id","right_column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "a"}, {Name: "b"}, {Name: "A_B_LEVENSHTEIN_SCORE"}}}, "xf.text.similarity", `{"table":"orders","left_column":"a","right_column":"b"}`, "duplicate_field"},
		{input, "xf.text.repeat", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.text.repeat", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.text.repeat", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.repeat", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{large, "xf.text.repeat", `{"table":"orders","column":"id","count":1024}`, "string_failed"},
		{input, "xf.text.slug", `{"table":"orders","column":"id","output_column":"sensitive\u0000"}`, "string_failed"},
		{input, "xf.text.slug", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.text.slug", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.text.slug", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.slug", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{input, "xf.text.strip_html", `{"table":"orders","column":"id","output_column":"sensitive\u0000"}`, "string_failed"},
		{input, "xf.text.strip_html", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.text.strip_html", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.text.strip_html", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.strip_html", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{input, "xf.text.reverse", `{"table":"orders","column":"id","output_column":"sensitive\u0000"}`, "string_failed"},
		{input, "xf.text.reverse", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.text.reverse", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.text.reverse", `{"table":"orders","column":"id","output_column":"id"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.reverse", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{input, "xf.text.padding", `{"table":"Orders","column":"id","length":1}`, "table_not_found"},
		{input, "xf.text.padding", `{"table":"orders","column":"ID","length":1}`, "field_not_found"},
		{input, "xf.text.padding", `{"table":"orders","column":"id","length":1025}`, "string_failed"},
		{input, "xf.text.padding", `{"table":"orders","column":"id","length":2,"side":"sensitive"}`, "string_failed"},
		{input, "xf.text.padding", `{"table":"orders","column":"id","length":1,"output_column":"id"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.text.padding", `{"table":"orders","column":"id","length":1,"output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.padding", `{"table":"orders","column":"id","length":1}`, "duplicate_field"},
		{input, "xf.text.base64", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.text.base64", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.text.base64", `{"table":"orders","column":"id","mode":"decode"}`, "invalid_base64"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{"0Y8="}, {"/w=="}}}, "xf.text.base64", `{"table":"orders","column":"id","mode":"decode"}`, "invalid_utf8"},
		{&table.Table{Columns: []table.Column{{Name: "id", Type: table.Integer}}}, "xf.text.base64", `{"table":"orders","column":"id"}`, "string_failed"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.text.base64", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.text.base64", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "body"}, {Name: "BODY_ENCODE"}}}, "xf.text.base64", `{"table":"orders","column":"body"}`, "duplicate_field"},
		{input, "xf.url.parse", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.url.parse", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.url.parse", `{"table":"orders","column":"id","kind":"sensitive"}`, "string_failed"},
		{input, "xf.url.parse", `{"table":"orders","column":"id","output_column":"sensitive\u0000"}`, "string_failed"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.url.parse", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{&table.Table{Columns: input.Columns}, "xf.url.parse", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "url"}, {Name: "URL_HOST"}}}, "xf.url.parse", `{"table":"orders","column":"url"}`, "duplicate_field"},
		{input, "xf.hash", `{"table":"orders","column":"id","algorithm":"sha512"}`, "string_failed"},
		{input, "xf.hash", `{"table":"orders","column":"id","output_column":"ID"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID_HASH"}}}, "xf.hash", `{"table":"orders","column":"id"}`, "duplicate_field"},
		{input, "xf.concat", `{"table":"Orders","column":"id"}`, "table_not_found"},
		{input, "xf.trim", `{"table":"orders","column":"ID"}`, "field_not_found"},
		{input, "xf.case", `{"table":"orders","column":"id","mode":"unknown"}`, "string_failed"},
		{input, "xf.length", `{"table":"orders","column":"id","unit":"other"}`, "string_failed"},
		{input, "xf.substring", `{"table":"orders","column":"id","start":0}`, "string_failed"},
		{input, "xf.substring", `{"table":"orders","column":"id","length":1.5}`, "string_failed"},
		{input, "xf.project", `{"table":"Orders","fields":["id"]}`, "table_not_found"},
		{&table.Table{}, "xf.sample", `{"table":"orders","count":0}`, "sample_failed"},
		{input, "xf.fill_constant", `{"table":"Orders","column":"id","value":"x"}`, "table_not_found"},
		{input, "xf.fill_constant", `{"table":"orders","column":"ID","value":""}`, "field_not_found"},
		{input, "xf.fill_forward", `{"table":"orders","column":"id","order_by":[{"column":"ID"}]}`, "field_not_found"},
		{input, "xf.fill_backward", `{"table":"orders","column":"id","group_by":["ID"],"order_by":[{"column":"id"}]}`, "field_not_found"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.fill_constant", `{"table":"orders","column":"id","value":"x"}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id", Type: table.Integer}}, Rows: [][]any{{int64(1)}}}, "xf.fill_constant", `{"table":"orders","column":"id","value":"sensitive"}`, "fill_failed"},
		{input, "xf.rank.filter", `{"table":"Orders","order_by":[{"column":"id"}],"count":1}`, "table_not_found"},
		{input, "xf.rank.filter", `{"table":"orders","group_by":["ID"],"order_by":[{"column":"id"}],"count":1}`, "field_not_found"},
		{input, "xf.rank.filter", `{"table":"orders","order_by":[{"column":"ID"}],"count":1}`, "field_not_found"},
		{input, "xf.rank.filter", `{"table":"orders","order_by":[{"column":"id"}],"count":0}`, "order_failed"},
		{input, "xf.rank.filter", `{"table":"orders","count":1}`, "order_failed"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.rank.filter", `{"table":"orders","order_by":[{"column":"id"}],"count":1}`, "duplicate_field"},
		{input, "xf.sample", `{"table":"Orders","count":1}`, "table_not_found"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.sample", `{"table":"orders","count":1}`, "duplicate_field"},
		{input, "xf.sample", `{"table":"orders","count":1,"seed":-1}`, "sample_failed"},
		{input, "xf.sample", `{"table":"orders","count":0.5}`, "sample_failed"},
		{input, "xf.reorder", `{"table":"orders","fields":["ID"]}`, "field_not_found"},
		{input, "xf.project", `{"table":"orders","fields":["id","id"]}`, "duplicate_field"},
		{input, "xf.dropcol", selectID, "empty_projection"},
		{input, "xf.rename", `{"table":"Orders","mapping":[{"from":"id","to":"new"}]}`, "table_not_found"},
		{input, "xf.rename", `{"table":"orders","mapping":[{"from":"ID","to":"new"}]}`, "field_not_found"},
		{input, "xf.rename", `{"table":"orders","mapping":[{"from":"id","to":"new"},{"from":"id","to":"old"}]}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "region"}}}, "xf.rename", `{"table":"orders","mapping":[{"from":"id","to":"region"}]}`, "duplicate_field"},
		{&table.Table{Columns: append(input.Columns, input.Columns...)}, "xf.project", selectID, "duplicate_field"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{}}}, "xf.project", selectID, "invalid_row_width"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{"sensitive", nil}}}, "xf.project", selectID, "invalid_row_width"},
		{input, "xf.cast", `{"table":"Orders","casts":[{"column":"id","target_type":"int32"}]}`, "table_not_found"},
		{input, "xf.cast", `{"table":"orders","casts":[{"column":"ID","target_type":"int32"}]}`, "field_not_found"},
		{input, "xf.cast", `{"table":"orders","casts":[{"column":"id","target_type":"int32"},{"column":"id","target_type":"string"}]}`, "duplicate_field"},
		{&table.Table{Columns: []table.Column{{Name: "id"}, {Name: "ID"}}}, "xf.cast", `{"table":"orders","casts":[{"column":"id","target_type":"int32"}]}`, "duplicate_field"},
		{input, "xf.cast", `{"table":"orders","on_error":"fail","casts":[{"column":"id","target_type":"int32"}]}`, "cast_failed"},
		{input, "xf.cast", `{"table":"orders","casts":[{"column":"id","target_type":"int32","on_error":"fail"}]}`, "cast_failed"},
	} {
		r := fieldRunner(t, tc.data)
		snap := fieldSnapshot(tc.component, tc.props)
		preview, previewErr := r.Preview(t.Context(), snap, "fields")
		run, runErr := r.Run(t.Context(), snap)
		require.Empty(t, preview.Tables)
		require.Empty(t, run.Nodes["fields"].Tables)

		for _, err := range []error{previewErr, runErr} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "fields", failure.NodeID)
			require.Equal(t, tc.code, failure.Code)
			require.NotContains(t, err.Error(), "sensitive")
		}
	}
}

func TestFieldListSample(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.project", `{"table":"orders","fields":["id"]}`)

	snap.SampleInputs = map[string][]byte{"src": []byte(`{
		"name":"orders","row_count":1,"rows":[[7,true]],
		"columns":[{"name":"id","type":"integer"},{"name":"paid","type":"boolean"}]
	}`)}

	for _, want := range []any{int64(7), true} {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Empty(t, preview.HTML)
		require.Equal(t, [][]any{{want}}, preview.Tables[1].Rows)

		snap.DSL.Nodes[1].Properties = []byte(
			`{"table":"orders","fields":["paid"]}`,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}

func TestRenameSampleAndConsumer(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.rename",
		`{"table":"orders","mapping":[{"from":"id","to":"order_id"}]}`,
	)

	snap.SampleInputs = map[string][]byte{"src": []byte(`{
		"name":"orders","row_count":1,"rows":[[7]],
		"columns":[{"name":"id","type":"integer"}]
	}`)}

	for _, name := range []string{"order_id", "changed"} {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(t, name, preview.Tables[1].Columns[0].Name)
		require.Equal(t, [][]any{{int64(7)}}, preview.Tables[1].Rows)

		snap.DSL.Nodes[1].Properties = []byte(
			`{"table":"orders","mapping":[{"from":"id","to":"changed"}]}`,
		)
	}

	snap.DSL.Nodes[2] = dsl.Node{
		ID: "next", Component: "xf.project", Inputs: []string{"fields"},
		Properties: []byte(`{"table":"result","fields":["id"]}`),
	}

	_, err := r.Preview(t.Context(), snap, "next")

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "next", failure.NodeID)
	require.Equal(t, "field_not_found", failure.Code)

	snap.DSL.Nodes[2].Properties = []byte(
		`{"table":"result","fields":["changed"]}`,
	)

	preview, err := r.Preview(t.Context(), snap, "next")
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(7)}}, preview.Tables[1].Rows)
}

// @D11.13.1 № 037.
func TestSplitList(t *testing.T) {
	t.Parallel()

	const props = `{"table":"orders","column":"tags","separator":"|","output_column":"parts"}`

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.split", props)

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"orders",
		"SELECT * FROM (VALUES ('чай||кофе|'), (NULL)) t(tags)",
	)
	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(parts), parts[3] FROM result",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)

	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	out := run.Nodes["fields"].Tables["result"]
	require.Equal(t, out.Columns, preview.Tables[1].Columns)
	require.Equal(t, out.Rows, preview.Tables[1].Rows)
	require.Equal(
		t,
		[][]any{{"чай||кофе|", `["чай","","кофе",""]`}, {nil, nil}},
		out.Rows,
	)
	require.Equal(
		t,
		[][]any{{"VARCHAR[]", "кофе"}, {"VARCHAR[]", nil}},
		run.FinalTables["next"].Rows,
	)
}

func TestSplitEmpty(t *testing.T) {
	t.Parallel()

	r := fieldRunner(
		t,
		&table.Table{
			Columns: []table.Column{{Name: "tags", Type: table.Integer}},
		},
	)
	snap := fieldSnapshot("xf.split", `{"table":"orders","column":"tags"}`)
	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	out := run.Nodes["fields"].Tables["result"]
	require.Equal(
		t,
		[]table.Column{{Name: "tags", Type: table.String}},
		out.Columns,
	)
	require.Empty(t, out.Rows)

	for _, props := range []string{
		`{"table":"orders","column":"tags","output_column":"TAGS"}`,
		`{"table":"orders","column":"secret"}`,
	} {
		snap = fieldSnapshot("xf.split", props)

		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "fields", failure.NodeID)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}

// @D11.13.2 № 037.
func TestStringTransforms(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component, options, typ string
		first, second           any
	}{
		{"xf.regex.match", `,"pattern":"я. +$"`, "BOOLEAN", true, nil},
		{"xf.text.replace", `,"search":"🌐","replacement":"!"`, "VARCHAR", " я!  ", nil},
		{"xf.text.match", `,"needle":"🌐","mode":"contains"`, "BOOLEAN", true, nil},
		{"xf.hash", `,"algorithm":"md5"`, "VARCHAR", "15f9fdc4dd8ce8046fcd05090a9aa2e6", nil},
		{"xf.hash", `,"algorithm":"sha1"`, "VARCHAR", "cb005801e9da48569e94d6e5e2dcc47ba0e67650", nil},
		{"xf.hash", `,"algorithm":"sha256"`, "VARCHAR", "ee18fac663001101ca5ea4d3782ab2223f6cc8ccd5e89630dea4fd105f2963a4", nil},
		{"xf.format", `,"pattern":"[%s] 100% done %%"`, "VARCHAR", "[ я🌐  ] 100% done %", nil},
		{"xf.concat", `,"suffix":"!"`, "VARCHAR", " я🌐  !", "!"},
		{"xf.trim", "", "VARCHAR", "я🌐", nil},
		{"xf.case", `,"mode":"upper"`, "VARCHAR", " Я🌐  ", nil},
		{"xf.length", `,"unit":"characters"`, "BIGINT", int64(5), nil},
		{"xf.length", `,"unit":"bytes"`, "BIGINT", int64(9), nil},
		{"xf.substring", `,"start":2.0,"length":2`, "VARCHAR", "я🌐", nil},
	} {
		snap := fieldSnapshot(
			tc.component,
			`{"table":"orders","column":"tag","output_column":"result"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,' я🌐  '),(2,NULL)) t(id,tag)`,
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(result), result FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			[][]any{{int64(1), " я🌐  ", tc.first}, {int64(2), nil, tc.second}},
			out.Rows,
		)
		require.Equal(
			t,
			[][]any{{tc.typ, tc.first}, {tc.typ, tc.second}},
			run.FinalTables["next"].Rows,
		)
	}
}

// @D11.13.2 № 037.
func TestStringSample(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.length", `{"table":"orders","column":"tag"}`)

	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":1,"columns":[{"name":"tag","type":"string"}],"rows":[["я🌐"]]}`,
		),
	}

	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{int64(2)}}, preview.Tables[1].Rows)

	for component, want := range map[string]string{
		"xf.text.repeat":     "я🌐я🌐",
		"xf.text.reverse":    "🌐я",
		"xf.text.slug":       "ya",
		"xf.text.strip_html": "я🌐",
	} {
		snap.DSL.Nodes[1].Component = component
		preview, err = r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Empty(t, preview.HTML)
		require.Equal(t, [][]any{{want}}, preview.Tables[1].Rows, component)
	}

	snap.DSL.Nodes[1].Component = "xf.text.tocolumns"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","delimiter":"🌐","output_columns":"a,b","drop_source":true}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я", nil}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.format"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","pattern":"[%s]"}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"[я🌐]"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.regex.match"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","pattern":"^я."}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{true}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.regex.extract"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","pattern":"^я(.)","group_index":1}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"🌐"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.regex"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","pattern":"я"}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"🌐"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.text.replace"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","search":"🌐"}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.text.match"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","needle":"🌐"}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я🌐", true}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.text.similarity"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","left_column":"tag","right_column":"tag"}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я🌐", int64(0)}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.text.padding"
	snap.DSL.Nodes[1].Properties = []byte(
		`{"table":"orders","column":"tag","length":3,"fill":""}`,
	)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{" я🌐"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.text.base64"
	snap.DSL.Nodes[1].Properties = []byte(`{"table":"orders","column":"tag"}`)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я🌐", "0Y/wn4yQ"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.url.parse"
	snap.DSL.Nodes[1].Properties = []byte(`{"table":"orders","column":"tag"}`)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(t, [][]any{{"я🌐", "я🌐"}}, preview.Tables[1].Rows)

	snap.DSL.Nodes[1].Component = "xf.hash"
	snap.DSL.Nodes[1].Properties = []byte(`{"table":"orders","column":"tag"}`)
	preview, err = r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.True(t, preview.Sampled)
	require.Empty(t, preview.HTML)
	require.Equal(
		t,
		[][]any{{"я🌐", "ee52bb009ad8cb64a3c95b98299071e2"}},
		preview.Tables[1].Rows,
	)
}

// @D11.13.2 № 037.
func TestStringEmpty(t *testing.T) {
	t.Parallel()

	r := fieldRunner(
		t,
		&table.Table{
			Columns: []table.Column{{Name: "tag", Type: table.Integer}},
		},
	)
	for _, component := range []string{"xf.format", "xf.concat", "xf.trim", "xf.text.reverse", "xf.text.repeat", "xf.text.slug", "xf.text.strip_html", "xf.case", "xf.length", "xf.substring"} {
		snap := fieldSnapshot(component, `{"table":"orders","column":"tag"}`)
		run, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Empty(t, out.Rows)

		want := table.Column{Name: "tag", Type: table.String}
		if component == "xf.length" {
			want.Type = table.Integer
		}

		require.Equal(t, []table.Column{want}, out.Columns)

		snap = fieldSnapshot(
			component,
			`{"table":"orders","column":"tag","output_column":"TAG"}`,
		)

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.Error(t, err)
		require.Empty(t, preview.Tables)

		run, err = r.Run(t.Context(), snap)

		var failure *pipeline.NodeError

		require.ErrorAs(t, err, &failure)
		require.Equal(t, "duplicate_field", failure.Code)
		require.Empty(t, run.Nodes["fields"].Tables)
	}
}

// @D11.13.3 № 037.
func TestFormatValue(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		props string
		rows  [][]any
	}{
		{`"id","pattern":"Заказ № %04d","output_column":"label"`, [][]any{{int64(42), "мир", "Заказ № 0042"}, {nil, "тест", nil}}},
		{`"id","pattern":"Заказ № %04d"`, [][]any{{"Заказ № 0042", "мир"}, {nil, "тест"}}},
		{`"id"`, [][]any{{"", "мир"}, {nil, "тест"}}},
		{`"tag","pattern":"%d"`, nil},
	} {
		snap := fieldSnapshot(
			"xf.format",
			`{"table":"orders","column":`+tc.props+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (42,'мир'),(NULL,'тест')) t(id,tag)`,
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		if tc.rows == nil {
			require.Error(t, err)
			require.Empty(t, preview.Tables)

			_, err = r.Run(ctx, snap)

			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "string_failed", failure.Code)
			require.NotContains(t, failure.Message, "мир")

			continue
		}

		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)
		require.Equal(t, tc.rows, preview.Tables[1].Rows)
		require.Equal(t, tc.rows, run.FinalTables["next"].Rows)
	}
}

// @D11.13.4 № 037.
func TestHashField(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.hash", `{"table":"orders","column":"tag"}`)

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"orders",
		`SELECT * FROM (VALUES (42,'abc'),(7,NULL)) t(id,tag)`,
	)
	require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

	preview, err := r.Preview(ctx, snap, "fields")
	require.NoError(t, err)

	run, err := r.Run(ctx, snap)
	require.NoError(t, err)

	out := run.Nodes["fields"].Tables["result"]
	require.Equal(t, out.Columns, preview.Tables[1].Columns)
	require.Equal(t, out.Rows, preview.Tables[1].Rows)
	require.Equal(
		t,
		table.Column{Name: "tag_hash", Type: table.String},
		out.Columns[2],
	)
	require.Equal(t, [][]any{
		{int64(42), "abc", "900150983cd24fb0d6963f7d28e17f72"},
		{int64(7), nil, nil},
	}, out.Rows)

	empty := fieldRunner(t, &table.Table{Columns: out.Columns[:2]})

	run, err = empty.Run(
		ctx,
		fieldSnapshot("xf.hash", `{"table":"orders","column":"tag"}`),
	)
	require.NoError(t, err)
	require.Empty(t, run.Nodes["fields"].Tables["result"].Rows)
	require.Equal(t, out.Columns, run.Nodes["fields"].Tables["result"].Columns)
}

// @D11.14.1 № 037.
func TestTextMatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, name        string
		first, second, third bool
	}{
		{"", "tag_contains", true, true, true},
		{`,"mode":"starts_with"`, "tag_starts_with", true, false, false},
		{`,"mode":"ends_with"`, "tag_ends_with", false, true, false},
	} {
		snap := fieldSnapshot(
			"xf.text.match",
			`{"table":"orders","column":"tag","needle":"."`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,'.A'),(2,'B.'),(3,'A.B'),(4,'AB'),(5,''),(6,NULL)) t(id,tag)`,
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			table.Column{Name: tc.name, Type: table.Boolean},
			out.Columns[2],
		)
		require.Equal(t, [][]any{
			{int64(1), ".A", tc.first},
			{int64(2), "B.", tc.second},
			{int64(3), "A.B", tc.third},
			{int64(4), "AB", false},
			{int64(5), "", false},
			{int64(6), nil, nil},
		}, out.Rows)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS id, '' AS tag WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)
		require.Empty(t, run.Nodes["fields"].Tables["result"].Rows)
		require.Equal(
			t,
			out.Columns,
			run.Nodes["fields"].Tables["result"].Columns,
		)
	}
}

// @D11.14.2 № 037.
func TestTextReplace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct{ replacement, first string }{
		{"-", "А-1-2"},
		{"", "А12"},
	} {
		snap := fieldSnapshot(
			"xf.text.replace",
			`{"table":"orders","column":"code","search":".","replacement":"`+tc.replacement+`","output_column":"clean"}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,'А.1.2'),(2,'А12'),(3,''),(4,NULL)) t(id,code)`,
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(t, []table.Column{
			{
				Name: "id",
				Type: table.Integer,
			},
			{Name: "code", Type: table.String},
			{Name: "clean", Type: table.String},
		}, out.Columns)
		require.Equal(t, [][]any{
			{int64(1), "А.1.2", tc.first},
			{int64(2), "А12", "А12"},
			{int64(3), "", ""},
			{int64(4), nil, nil},
		}, out.Rows)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS id, '' AS code WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)
		require.Empty(t, run.FinalTables["next"].Rows)
		require.Equal(t, out.Columns, run.FinalTables["next"].Columns)
	}
}

// @D11.14.3 № 037.
func TestRegexMatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		option, name string
		rows         [][]any
	}{
		{"", "tag", [][]any{
			{int64(1), true}, {int64(2), false}, {int64(3), false}, {int64(4), false}, {int64(5), nil},
		}},
		{`,"output_column":"found"`, "found", [][]any{
			{int64(1), "xA12!", true}, {int64(2), "a12", false}, {int64(3), "A", false}, {int64(4), "", false}, {int64(5), nil, nil},
		}},
	} {
		snap := fieldSnapshot(
			"xf.regex.match",
			`{"table":"orders","column":"tag","pattern":"A[0-9]+"`+tc.option+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,'xA12!'),(2,'a12'),(3,'A'),(4,''),(5,NULL)) t(id,tag)`,
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			table.Column{Name: tc.name, Type: table.Boolean},
			out.Columns[len(out.Columns)-1],
		)
		require.Equal(t, tc.rows, out.Rows)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS id, '' AS tag WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)
		require.Empty(t, run.FinalTables["next"].Rows)
		require.Equal(t, out.Columns, run.FinalTables["next"].Columns)
	}
}

// @D11.14.4 № 037.
func TestRegexExtract(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, name, query string
		rows                 [][]any
	}{
		{"", "tag", "typeof(tag), tag", [][]any{{int64(1), "A-12"}, {int64(2), ""}, {int64(3), nil}}},
		{`,"group_index":2.0`, "tag", "typeof(tag), tag", [][]any{{int64(1), "12"}, {int64(2), ""}, {int64(3), nil}}},
		{`,"group_names":"kind, num","group_index":9,"output_column":"part"`, "part", "part.kind, part.num", [][]any{
			{int64(1), "xA-12 B-34", `{"kind":"A","num":"12"}`}, {int64(2), "a-12", `{"kind":"","num":""}`}, {int64(3), nil, nil},
		}},
	} {
		snap := fieldSnapshot(
			"xf.regex.extract",
			`{"table":"orders","column":"tag","pattern":"([A-Z])-([0-9]+)"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,'xA-12 B-34'),(2,'a-12'),(3,NULL)) t(id,tag)`,
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT "+tc.query+" FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			table.Column{Name: tc.name, Type: table.String},
			out.Columns[len(out.Columns)-1],
		)
		require.Equal(t, tc.rows, out.Rows)

		if tc.name == "part" {
			require.Equal(
				t,
				[][]any{{"A", "12"}, {"", ""}, {nil, nil}},
				run.FinalTables["next"].Rows,
			)
		} else {
			require.Equal(
				t,
				[]any{"VARCHAR", tc.rows[0][1]},
				run.FinalTables["next"].Rows[0],
			)
		}

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS id, '' AS tag WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)

		empty := run.Nodes["fields"].Tables["result"]
		require.Empty(t, empty.Rows)
		require.Equal(t, out.Columns, empty.Columns)
	}
}

// @D11.14.5 № 037.
func TestRegexReplace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, name string
		rows          [][]any
	}{
		{"", "tag", [][]any{{int64(1), "12/A 34/B"}, {int64(2), "a-12"}, {int64(3), nil}}},
		{`,"output_column":"code"`, "code", [][]any{
			{int64(1), "A-12 B-34", "12/A 34/B"}, {int64(2), "a-12", "a-12"}, {int64(3), nil, nil},
		}},
	} {
		snap := fieldSnapshot(
			"xf.regex",
			`{"table":"orders","column":"tag","pattern":"([A-Z])-([0-9]+)","replacement":"\\2/\\1"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			`SELECT * FROM (VALUES (1,'A-12 B-34'),(2,'a-12'),(3,NULL)) t(id,tag)`,
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof("+tc.name+") FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(t, tc.rows, out.Rows)
		require.Equal(t, "VARCHAR", run.FinalTables["next"].Rows[0][0])

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS id, '' AS tag WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)

		empty := run.Nodes["fields"].Tables["result"]
		require.Empty(t, empty.Rows)
		require.Equal(t, out.Columns, empty.Columns)
	}
}

// @D11.15.1 № 037.
func TestURLParse(t *testing.T) {
	t.Parallel()

	const url = "https://Пример.рф:08443/путь%20А?a=1&b=2#итог"

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct{ options, name, first, second string }{
		{"", "url_host", "Пример.рф", "example.org"},
		{`,"kind":"path","output_column":"page"`, "page", "/путь%20А", ""},
	} {
		snap := fieldSnapshot(
			"xf.url.parse",
			`{"table":"visits","column":"url"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"visits",
			`SELECT * FROM (VALUES (1,'`+url+`'), (2,'example.org'), (3,'https://user@example.org/'), (4,''), (5,NULL)) t(id,url)`,
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof("+tc.name+") FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(t, []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "url", Type: table.String},
			{Name: tc.name, Type: table.String},
		}, out.Columns)
		require.Equal(t, "VARCHAR", run.FinalTables["next"].Rows[0][0])
		require.Equal(t, [][]any{
			{int64(1), url, tc.first},
			{int64(2), "example.org", tc.second},
			{int64(3), "https://user@example.org/", ""},
			{int64(4), "", ""},
			{int64(5), nil, nil},
		}, out.Rows)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"visits",
			"SELECT 1 AS id, '' AS url WHERE FALSE",
		)
		run, err = r.Run(ctx, snap)
		require.NoError(t, err)
		require.Empty(t, run.Nodes["fields"].Tables["result"].Rows)
		require.Equal(
			t,
			out.Columns,
			run.Nodes["fields"].Tables["result"].Columns,
		)
	}
}

// № 037 @D11.15.2.
func TestTextSimilarity(t *testing.T) {
	t.Parallel()

	const source = `SELECT * FROM (VALUES (1,'аб','ба'),(2,'🐈',''),(3,'',''),(4,NULL,'кот'),(5,'кот','кот')) t(id,a,b)`

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, name, typ string
		want               []any
	}{
		{"", "a_b_levenshtein_score", "BIGINT", []any{int64(2), int64(1), int64(0), nil, int64(0)}},
		{`,"algorithm":"damerau_levenshtein","output_column":"score"`, "score", "BIGINT", []any{int64(1), int64(1), int64(0), nil, int64(0)}},
		{`,"algorithm":"jaccard","output_column":"score"`, "score", "DOUBLE", []any{1., 0., 1., nil, 1.}},
		{`,"algorithm":"jaro_winkler","output_column":"score"`, "score", "DOUBLE", []any{0., 0., 1., nil, 1.}},
	} {
		snap := fieldSnapshot(
			"xf.text.similarity",
			`{"table":"names","left_column":"a","right_column":"b"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode("src", "names", source)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(first("+tc.name+")) FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		for _, rows := range []int{5, 0} {
			preview, err := r.Preview(ctx, snap, "fields")
			require.NoError(t, err)

			run, err := r.Run(ctx, snap)
			require.NoError(t, err)

			in := run.Nodes["src"].Tables["names"]
			out := run.Nodes["fields"].Tables["result"]
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Equal(t, out.Rows, preview.Tables[1].Rows)
			require.Len(t, out.Rows, rows)
			require.Len(t, out.Columns, 4)
			require.Equal(t, in.Columns, out.Columns[:3])
			require.Equal(t, tc.name, out.Columns[3].Name)
			require.Equal(t, tc.typ, run.FinalTables["next"].Rows[0][0])

			for i, row := range out.Rows {
				require.Equal(t, in.Rows[i], row[:3])
				require.Equal(t, tc.want[i], row[3])
			}

			snap.DSL.Nodes[0] = sqlNode("src", "names", source+" WHERE FALSE")
		}
	}
}

// № 037 @D11.15.3.
func TestTextBase64(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.text.base64",
		`{"table":"messages","column":"body"}`,
	)

	snap.DSL.Nodes[2] = dsl.Node{
		ID:        "decoded",
		Component: "xf.text.base64",
		Inputs:    []string{"fields"},
		Properties: []byte(
			`{"table":"result","column":"body_encode","mode":"decode","output_column":"original"}`,
		),
	}
	snap.DSL.Nodes = append(
		snap.DSL.Nodes[:3],
		sqlNode(
			"next",
			"",
			"SELECT typeof(first(body_encode)), typeof(first(original)) FROM decoded",
			"decoded",
		),
		sink("next"),
	)

	for _, filter := range []string{"", " WHERE FALSE"} {
		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"messages",
			`SELECT * FROM (VALUES (1,'я'),(2,'я🌐'),(3,''),(4,NULL)) t(id,body)`+filter,
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "decoded")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["decoded"].Tables["decoded"]
		require.Equal(
			t,
			[]table.Column{
				{Name: "id", Type: table.Integer},
				{Name: "body", Type: table.String},
				{Name: "body_encode", Type: table.String},
				{Name: "original", Type: table.String},
			},
			out.Columns,
		)
		require.Equal(
			t,
			[]any{"VARCHAR", "VARCHAR"},
			run.FinalTables["next"].Rows[0],
		)
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)

		if filter != "" {
			require.Empty(t, out.Rows)

			continue
		}

		require.Equal(
			t,
			[][]any{
				{int64(1), "я", "0Y8=", "я"},
				{int64(2), "я🌐", "0Y/wn4yQ", "я🌐"},
				{int64(3), "", "", ""},
				{int64(4), nil, nil, nil},
			},
			out.Rows,
		)
	}
}

// № 037 @D11.15.4.
func TestTextPadding(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	columns := []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: "code", Type: table.String},
	}

	for _, tc := range []struct {
		options, field string
		columns        []table.Column
		rows           [][]any
	}{
		{`"fill":"0"`, "code", columns, [][]any{
			{int64(1), "00я🌐"}, {int64(2), "абвг"}, {int64(3), "0000"}, {int64(4), nil},
		}},
		{
			`"side":"right","fill":"абв","output_column":"padded"`, "padded",
			append(columns, table.Column{Name: "padded", Type: table.String}),
			[][]any{
				{int64(1), "я🌐", "я🌐аб"},
				{int64(2), "абвгд", "абвг"},
				{int64(3), "", "абва"},
				{int64(4), nil, nil},
			},
		},
	} {
		snap := fieldSnapshot(
			"xf.text.padding",
			`{"table":"orders","column":"code","length":4,`+tc.options+`}`,
		)

		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(first("+tc.field+")) FROM result",
			"fields",
		)

		for _, filter := range []string{"", " WHERE FALSE"} {
			snap.DSL.Nodes[0] = sqlNode(
				"src",
				"orders",
				`SELECT * FROM (VALUES (1,'я🌐'),(2,'абвгд'),(3,''),(4,NULL)) t(id,code)`+filter,
			)
			require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

			preview, err := r.Preview(ctx, snap, "fields")
			require.NoError(t, err)

			run, err := r.Run(ctx, snap)
			require.NoError(t, err)

			out := run.Nodes["fields"].Tables["result"]
			require.Equal(t, tc.columns, out.Columns)
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Equal(t, out.Rows, preview.Tables[1].Rows)
			require.Equal(t, [][]any{{"VARCHAR"}}, run.FinalTables["next"].Rows)

			if filter == "" {
				require.Equal(t, tc.rows, out.Rows)
			} else {
				require.Empty(t, out.Rows)
			}
		}
	}
}

// № 037 @D11.15.4.
func TestNumericPadding(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.text.padding",
		`{"table":"orders","column":"id","length":5,"fill":"0"}`,
	)

	snap.DSL.Nodes[0] = sqlNode("src", "orders", "SELECT 42 AS id")
	snap.DSL.Nodes[1].Output = ""
	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(id), id FROM fields",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

	run, err := r.Run(ctx, snap)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{"VARCHAR", "00042"}},
		run.FinalTables["next"].Rows,
	)
}

// № 037 @D11.15.5 @D11.15.6 @D11.15.7 @D11.15.8 @D11.16.2.
func TestTextFieldTransforms(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	columns := []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: "code", Type: table.String},
	}

	const (
		parts   = "(1,'чай::::лишнее'),(2,' кофе'),(3,''),(4,NULL),(5,'а::б::в')"
		strip   = "(1,'<p>А &amp; Б</p><p>В<br>Г</p>'),(2,'<script>x()</script><style>b{}</style>'),(3,'2 < 3 > 1'),(4,NULL)"
		slug    = "(1,'Щука и ёж!'),(2,'Отчёт за 2026'),(3,'!!!'),(4,NULL)"
		reverse = "(1,' яА'),(2,'яé👩‍💻👍🏽'),(3,''),(4,NULL)"
		repeat  = "(1,' я🌐'),(2,''),(3,NULL)"
	)

	for _, tc := range []struct {
		component, values, options string
		columns                    []table.Column
		rows                       [][]any
	}{
		{
			"xf.text.tocolumns", parts, `,"delimiter":"::","output_columns":"a, b"`,
			append(columns, table.Column{Name: "a", Type: table.String}, table.Column{Name: "b", Type: table.String}),
			[][]any{
				{int64(1), "чай::::лишнее", "чай", nil},
				{int64(2), " кофе", " кофе", nil},
				{int64(3), "", nil, nil},
				{int64(4), nil, nil, nil},
				{int64(5), "а::б::в", "а", "б"},
			},
		},
		{"xf.text.strip_html", strip, "", columns, [][]any{
			{int64(1), "А & Б В Г"}, {int64(2), ""}, {int64(3), "2 < 3 > 1"}, {int64(4), nil},
		}},
		{"xf.text.strip_html", strip, `,"output_column":"plain"`, append(columns, table.Column{Name: "plain", Type: table.String}), [][]any{
			{int64(1), "<p>А &amp; Б</p><p>В<br>Г</p>", "А & Б В Г"},
			{int64(2), "<script>x()</script><style>b{}</style>", ""},
			{int64(3), "2 < 3 > 1", "2 < 3 > 1"},
			{int64(4), nil, nil},
		}},
		{"xf.text.slug", slug, "", columns, [][]any{
			{int64(1), "shchuka-i-ezh"}, {int64(2), "otchet-za-2026"}, {int64(3), ""}, {int64(4), nil},
		}},
		{"xf.text.slug", slug, `,"output_column":"slug"`, append(columns, table.Column{Name: "slug", Type: table.String}), [][]any{
			{int64(1), "Щука и ёж!", "shchuka-i-ezh"},
			{int64(2), "Отчёт за 2026", "otchet-za-2026"},
			{int64(3), "!!!", ""},
			{int64(4), nil, nil},
		}},
		{"xf.text.reverse", reverse, "", columns, [][]any{
			{int64(1), "Ая "}, {int64(2), "👍🏽👩‍💻éя"}, {int64(3), ""}, {int64(4), nil},
		}},
		{
			"xf.num.bucketize", "(1,-1),(2,0),(3,25),(4,50),(5,75),(6,99),(7,100),(8,101)", `,"buckets":4`,
			[]table.Column{columns[0], {Name: "code", Type: table.Integer}},
			[][]any{
				{int64(1), int64(0)},
				{int64(2), int64(1)},
				{int64(3), int64(2)},
				{int64(4), int64(3)},
				{int64(5), int64(4)},
				{int64(6), int64(4)},
				{int64(7), int64(5)},
				{int64(8), int64(5)},
			},
		},
		{
			"xf.num.bucketize", "(1,17),(2,18),(3,64),(4,65)", `,"bounds":"18, 65","output_column":"group_name"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Integer}, {Name: "group_name", Type: table.String}},
			[][]any{{int64(1), int64(17), "<18"}, {int64(2), int64(18), "18–65"}, {int64(3), int64(64), "18–65"}, {int64(4), int64(65), "≥65"}},
		},
		{
			"xf.num.bucketize", "(1,-1::DOUBLE),(2,0),(3,NULL),(4,'NaN'),(5,'inf'),(6,'-inf')", `,"bounds":"0","labels":"A's, B?"`,
			columns,
			[][]any{{int64(1), "A's"}, {int64(2), "B?"}, {int64(3), nil}, {int64(4), nil}, {int64(5), nil}, {int64(6), nil}},
		},
		{
			"xf.num.sqrt", "(1, 0::DOUBLE), (2, -4), (3, 2.25)", `,"output_column":"side"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}, {Name: "side", Type: table.Number}},
			[][]any{{int64(1), 0.0, 0.0}, {int64(2), -4.0, nil}, {int64(3), 2.25, 1.5}},
		},
		{
			"xf.num.sqrt", "(1, 9::DOUBLE), (2, 0), (3, -4), (4, NULL), (5, 'NaN'), (6, 'inf'), (7, '-inf'), (8, 0.25)", "",
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), 3.0}, {int64(2), 0.0}, {int64(3), nil}, {int64(4), nil}, {int64(5), nil}, {int64(6), nil}, {int64(7), nil}, {int64(8), 0.5}},
		},
		{
			"xf.num.power", "(1, -4::DOUBLE), (2, 9), (3, 0), (4, NULL)", `,"exponent":0.5,"output_column":"score"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}, {Name: "score", Type: table.Number}},
			[][]any{{int64(1), -4.0, nil}, {int64(2), 9.0, 3.0}, {int64(3), 0.0, 0.0}, {int64(4), nil, nil}},
		},
		{
			"xf.num.power", "(1, -3), (2, 1e200), (3, 4)", "",
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), 9.0}, {int64(2), nil}, {int64(3), 16.0}},
		},
		{
			"xf.num.power", "(1, -2), (2, 0), (3, 4)", `,"exponent":-1`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), -0.5}, {int64(2), nil}, {int64(3), 0.25}},
		},
		{
			"xf.num.power", "(1, 0::DOUBLE), (2, -2), (3, NULL), (4, 'NaN'), (5, 'inf'), (6, '-inf')", `,"exponent":0`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), 1.0}, {int64(2), 1.0}, {int64(3), nil}, {int64(4), nil}, {int64(5), nil}, {int64(6), nil}},
		},
		{
			"xf.num.log", "(1, 8::DOUBLE), (2, 0.25), (3, 0), (4, NULL)", `,"base":0.5,"output_column":"score"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}, {Name: "score", Type: table.Number}},
			[][]any{{int64(1), 8.0, -3.0}, {int64(2), 0.25, 2.0}, {int64(3), 0.0, nil}, {int64(4), nil, nil}},
		},
		{
			"xf.num.log", "(1, 0::DOUBLE), (2, -1), (3, 'NaN'), (4, 'inf'), (5, '-inf'), (6, NULL), (7, 4)", `,"base":2`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), nil}, {int64(2), nil}, {int64(3), nil}, {int64(4), nil}, {int64(5), nil}, {int64(6), nil}, {int64(7), 2.0}},
		},
		{
			"xf.num.abs", "(1, '-9223372036854775808'::BIGINT), (2, 5), (3, NULL)", `,"output_column":"magnitude"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Integer}, {Name: "magnitude", Type: table.String}},
			[][]any{{int64(1), int64(-9223372036854775808), "9223372036854775808"}, {int64(2), int64(5), "5"}, {int64(3), nil, nil}},
		},
		{
			"xf.num.abs", "(1, '-170141183460469231731687303715884105728'::HUGEINT), (2, -9007199254740993), (3, 0)", "",
			columns,
			[][]any{{int64(1), nil}, {int64(2), "9007199254740993"}, {int64(3), "0"}},
		},
		{
			"xf.num.mod", "(1, 7), (2, -7), (3, 5), (4, NULL)", `,"divisor":"-2.5","output_column":"rest"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Integer}, {Name: "rest", Type: table.String}},
			[][]any{{int64(1), int64(7), "2.0"}, {int64(2), int64(-7), "-2.0"}, {int64(3), int64(5), "0.0"}, {int64(4), nil, nil}},
		},
		{
			"xf.num.mod", "(1, 7), (2, -7), (3, 5), (4, NULL)", `,"divisor":"2.5"`,
			[]table.Column{columns[0], {Name: "code", Type: table.String}},
			[][]any{{int64(1), "2.0"}, {int64(2), "-2.0"}, {int64(3), "0.0"}, {int64(4), nil}},
		},
		{
			"xf.num.round", "(1, 15.00), (2, -25.00), (3, NULL)", `,"decimals":-1,"output_column":"rounded"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}, {Name: "rounded", Type: table.String}},
			[][]any{{int64(1), 15.0, "20"}, {int64(2), -25.0, "-30"}, {int64(3), nil, nil}},
		},
		{
			"xf.num.round", "(1, 2.5), (2, -2.5), (3, NULL)", "",
			[]table.Column{columns[0], {Name: "code", Type: table.String}},
			[][]any{{int64(1), "3"}, {int64(2), "-3"}, {int64(3), nil}},
		},
		{
			"xf.dt.epoch", "(1, -0.125), (2, NULL)", `,"mode":"from","output_column":"ts"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Number}, {Name: "ts", Type: table.DateTime}},
			[][]any{{int64(1), -0.125, time.UnixMicro(-125000).UTC()}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.epoch", "(1, TIMESTAMP '1969-12-31 23:59:59.5'), (2, NULL)", "",
			[]table.Column{columns[0], {Name: "code", Type: table.Number}},
			[][]any{{int64(1), -0.5}, {int64(2), nil}},
		},
		{
			"xf.dt.tz", "(1, TIMESTAMPTZ '2024-01-01 01:00:00+00'), (2, NULL)", `,"timezone":"America/New_York","output_column":"local_time"`,
			[]table.Column{columns[0], {Name: "code", Type: table.DateTime}, {Name: "local_time", Type: table.DateTime}},
			[][]any{{int64(1), time.Date(2024, 1, 1, 1, 0, 0, 0, time.UTC), time.Date(2023, 12, 31, 20, 0, 0, 0, time.UTC)}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.bin", "(1, TIMESTAMP '1970-01-01 00:04:59.999999'), (2, NULL)", `,"output_column":"slot"`,
			[]table.Column{columns[0], {Name: "code", Type: table.DateTime}, {Name: "slot", Type: table.DateTime}},
			[][]any{{int64(1), time.Date(1970, 1, 1, 0, 4, 59, 999999000, time.UTC), time.Unix(0, 0).UTC()}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.trunc", "(1, TIMESTAMP '2024-05-05 13:15:55.989'), (2, NULL)", `,"unit":"week","output_column":"monday"`,
			[]table.Column{columns[0], {Name: "code", Type: table.DateTime}, {Name: "monday", Type: table.DateTime}},
			[][]any{{int64(1), time.Date(2024, 5, 5, 13, 15, 55, 989000000, time.UTC), time.Date(2024, 4, 29, 0, 0, 0, 0, time.UTC)}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.add", "(1, DATE '2024-01-31'), (2, NULL)", `,"unit":"month","output_column":"due"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Date}, {Name: "due", Type: table.DateTime}},
			[][]any{{int64(1), time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.extract", "(1, DATE '2024-02-29'), (2, NULL)", `,"unit":"quarter","output_column":"q"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Date}, {Name: "q", Type: table.Integer}},
			[][]any{{int64(1), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), int64(1)}, {int64(2), nil, nil}},
		},
		{
			"xf.dt.format", "(1, DATE '2024-02-29'), (2, NULL)", `,"format":"%d.%m.%Y","output_column":"label"`,
			[]table.Column{columns[0], {Name: "code", Type: table.Date}, {Name: "label", Type: table.String}},
			[][]any{{int64(1), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), "29.02.2024"}, {int64(2), nil, nil}},
		},
		{"xf.dt.parse", "(1, 42)", "", []table.Column{columns[0], {Name: "code", Type: table.Date}}, [][]any{{int64(1), nil}}},
		{"xf.text.reverse", reverse, `,"output_column":"reversed"`, append(columns, table.Column{Name: "reversed", Type: table.String}), [][]any{
			{int64(1), " яА", "Ая "},
			{int64(2), "яé👩‍💻👍🏽", "👍🏽👩‍💻éя"},
			{int64(3), "", ""},
			{int64(4), nil, nil},
		}},
		{"xf.text.repeat", repeat, "", columns, [][]any{
			{int64(1), " я🌐 я🌐"}, {int64(2), ""}, {int64(3), nil},
		}},
		{"xf.text.repeat", repeat, `,"count":0,"output_column":"repeated"`, append(columns, table.Column{Name: "repeated", Type: table.String}), [][]any{
			{int64(1), " я🌐", ""}, {int64(2), "", ""}, {int64(3), nil, nil},
		}},
	} {
		snap := fieldSnapshot(
			tc.component,
			`{"table":"orders","column":"code"`+tc.options+`}`,
		)
		for _, filter := range []string{"", " WHERE FALSE"} {
			snap.DSL.Nodes[0] = sqlNode(
				"src",
				"orders",
				"SELECT * FROM (VALUES "+tc.values+") t(id,code)"+filter,
			)
			require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

			preview, err := r.Preview(ctx, snap, "fields")
			require.NoError(t, err)

			run, err := r.Run(ctx, snap)
			require.NoError(t, err)

			out := run.Nodes["fields"].Tables["result"]
			require.Equal(t, tc.columns, out.Columns)
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Equal(t, out.Rows, preview.Tables[1].Rows)

			if filter == "" {
				require.Equal(t, tc.rows, out.Rows)
			} else {
				require.Empty(t, out.Rows)
			}
		}
	}

	const instant = "TIMESTAMPTZ '2024-02-29 00:15:00+03'"

	for _, tc := range []struct {
		component, options, value, want string
	}{
		{"xf.text.tocolumns", `,"delimiter":"2","output_columns":"id","drop_source":true`, "120", "1"},
		{"xf.dt.format", "", "DATE '2024-02-29'", "2024-02-29"},
		{"xf.dt.format", `,"format":"%d/%m/%Y"`, "DATE '2024-02-29'", "29/02/2024"},
		{"xf.dt.format", `,"format":"%Y-%m-%d %H:%M:%S"`, "DATE '2024-02-29'", "2024-02-29 00:00:00"},
		{"xf.dt.format", `,"format":"%Y-%m-%d %H:%M:%S"`, "TIMESTAMP '2024-02-29 00:15:00'", "2024-02-29 00:15:00"},
		{"xf.dt.format", "", instant, "2024-02-28"},
		{"xf.dt.format", `,"format":"%Y-%m-%dT%H:%M:%S%z"`, instant, "2024-02-28T21:15:00+00:00"},
		{"xf.dt.format", `,"format":"%Y-%m-%d %H:%M:%S%z"`, instant, "2024-02-28 21:15:00+00:00"},
		{"xf.text.reverse", "", "120", "021"},
		{"xf.text.slug", "", "120", "120"},
		{"xf.text.strip_html", "", "120", "120"},
		{"xf.text.repeat", `,"count":3`, "42", "424242"},
	} {
		snap := fieldSnapshot(
			tc.component,
			`{"table":"orders","column":"id"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT "+tc.value+" AS id",
		)
		snap.DSL.Nodes[1].Output = ""
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(id), id FROM fields",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)
		require.Equal(t, [][]any{{tc.want}}, preview.Tables[1].Rows)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)
		require.Equal(
			t,
			[][]any{{"VARCHAR", tc.want}},
			run.FinalTables["next"].Rows,
		)
	}
}

// @D11.15.9 № 037.
func TestTextToColumnsDrop(t *testing.T) {
	t.Parallel()

	const props = `{"table":"orders","column":"code","delimiter":" ","output_columns":"code, b","drop_source":true}`

	snap := fieldSnapshot("xf.text.tocolumns", props)
	id := table.Column{Name: "id", Type: table.Integer}
	code := table.Column{Name: "code", Type: table.String}
	duration := table.Column{Name: "duration", Type: table.Duration}
	b := table.Column{Name: "b", Type: table.String}

	for _, input := range []*table.Table{
		{Columns: []table.Column{id, code, duration}, Rows: [][]any{{int64(1), "x y", time.Nanosecond}}},
		{Columns: []table.Column{code, id, duration}, Rows: [][]any{{"x y", int64(1), time.Nanosecond}}},
	} {
		run, err := fieldRunner(t, input).Run(t.Context(), snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, []table.Column{id, duration, code, b}, out.Columns)
		require.Equal(
			t,
			[][]any{{int64(1), time.Nanosecond, "x", "y"}},
			out.Rows,
		)
	}
}

// @D11.16.1 № 037.
func TestDateTimeParse(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	day := time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)
	local := day.Add(15 * time.Minute)
	instant := local.Add(-3 * time.Hour)

	for _, tc := range []struct {
		options, input, sqlType string
		want                    time.Time
	}{
		{"", "2024-02-29", "DATE", day},
		{`,"format":"%d.%m.%Y"`, "29.02.2024", "DATE", day},
		{`,"format":"%d/%m/%Y"`, "29/02/2024", "DATE", day},
		{`,"format":"%Y-%m-%d %H:%M:%S"`, "2024-02-29 00:15:00", "TIMESTAMP", local},
		{`,"format":"%Y-%m-%dT%H:%M:%S%z"`, "2024-02-29T00:15:00+03:00", "TIMESTAMP WITH TIME ZONE", instant},
		{`,"format":"%Y-%m-%d %H:%M:%S%z"`, "2024-02-29 00:15:00+03:00", "TIMESTAMP WITH TIME ZONE", instant},
	} {
		snap := fieldSnapshot(
			"xf.dt.parse",
			`{"table":"orders","column":"raw","output_column":"parsed"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT * FROM (VALUES ('"+tc.input+"'), ('2023-02-29'), (NULL), "+
				"('epoch'), ('infinity'), ('1-2-3'), ('2024-02-29 1:5:4')) t(raw)",
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(parsed), parsed FROM result WHERE parsed IS NOT NULL",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)

		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Equal(
			t,
			[][]any{
				{tc.input, tc.want},
				{"2023-02-29", nil},
				{nil, nil},
				{"epoch", nil},
				{"infinity", nil},
				{"1-2-3", nil},
				{"2024-02-29 1:5:4", nil},
			},
			out.Rows,
		)
		require.Equal(
			t,
			[][]any{{tc.sqlType, tc.want}},
			run.FinalTables["next"].Rows,
		)
	}
}

// @D11.16.3 @D11.16.5 @D11.16.6 @D11.16.8 @D11.16.10 @D11.17.1 № 037.
func TestDateTimeAndNumericTransforms(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	const (
		stamp   = "TIMESTAMP '2024-03-01 00:00:00.500'"
		instant = "TIMESTAMPTZ '1970-01-01 00:00:00.500+03'"
	)

	for _, tc := range []struct {
		component, options, input, sqlType string
		want                               any
	}{
		{"xf.num.bucketize", `,"low":-1,"high":1,"buckets":100`, "-0.5::FLOAT", "BIGINT", int64(26)},
		{"xf.num.bucketize", `,"high":1`, "0.3::DECIMAL(2,1)", "BIGINT", int64(4)},
		{"xf.num.bucketize", `,"bounds":"0.3"`, "0.3::DOUBLE", "VARCHAR", "≥0.3"},
		{"xf.num.bucketize", "", "NULL::DOUBLE", "BIGINT", nil},
		{"xf.num.sqrt", "", "2::BIGINT", "DOUBLE", math.Sqrt2},
		{"xf.num.sqrt", "", "2.25::DECIMAL(8,2)", "DOUBLE", 1.5},
		{"xf.num.sqrt", "", "0.25::FLOAT", "DOUBLE", 0.5},
		{"xf.num.sqrt", "", "9::DOUBLE", "DOUBLE", 3.0},
		{"xf.num.power", `,"exponent":3`, "-8::BIGINT", "DOUBLE", -512.0},
		{"xf.num.power", `,"exponent":0.5`, "4::FLOAT", "DOUBLE", 2.0},
		{"xf.num.power", "", "1.25::DECIMAL(8,2)", "DOUBLE", 1.5625},
		{"xf.num.power", `,"exponent":1.0000000000000002`, "-2::DOUBLE", "DOUBLE", nil},
		{"xf.num.log", "", "1", "DOUBLE", 0.0},
		{"xf.num.log", "", "2::BIGINT", "DOUBLE", math.Ln2},
		{"xf.num.log", `,"base":2`, "8::FLOAT", "DOUBLE", 3.0},
		{"xf.num.log", `,"base":2`, "0.25::DECIMAL(8,2)", "DOUBLE", -2.0},
		{"xf.num.log", `,"base":1.0000000000000002`, "'1.0000000000000002'::DOUBLE", "DOUBLE", 1.0},
		{"xf.num.abs", "", "-7.25::DOUBLE", "DOUBLE", 7.25},
		{"xf.num.abs", "", "-7.25::FLOAT", "DOUBLE", 7.25},
		{"xf.num.mod", `,"divisor":"2.5"`, "-7.25::DOUBLE", "DOUBLE", -2.25},
		{"xf.num.mod", `,"divisor":"-2.5"`, "7.25::FLOAT", "DOUBLE", 2.25},
		{"xf.num.round", `,"decimals":2`, "1.005::DOUBLE", "DOUBLE", 1.0},
		{"xf.num.round", `,"decimals":18`, "1.25::DOUBLE", "DOUBLE", 1.25},
		{"xf.num.round", `,"decimals":6`, "9876.5432109::FLOAT", "DOUBLE", 9876.542969},
		{"xf.num.round", `,"decimals":-2`, "150::UINTEGER", "BIGINT", int64(200)},
		{"xf.num.round", `,"decimals":-18`, "500000000000000000::BIGINT", "BIGINT", int64(1000000000000000000)},
		{"xf.dt.epoch", "", "DATE '1970-01-02'", "DOUBLE", 86400.0},
		{"xf.dt.epoch", `,"mode":"to"`, instant, "DOUBLE", -10799.5},
		{"xf.dt.epoch", `,"mode":"from"`, "0", "TIMESTAMP", time.Unix(0, 0).UTC()},
		{"xf.dt.epoch", `,"mode":"from"`, "-0.5::DOUBLE", "TIMESTAMP", time.UnixMicro(-500000).UTC()},
		{"xf.dt.epoch", `,"mode":"from"`, "-0.0000005", "TIMESTAMP", time.UnixMicro(-1).UTC()},
		{"xf.dt.epoch", `,"mode":"from"`, "0.0000005", "TIMESTAMP", time.UnixMicro(1).UTC()},
		{"xf.dt.epoch", `,"mode":"from"`, "-62167219200::HUGEINT", "TIMESTAMP", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.epoch", `,"mode":"from"`, "253402300799.999999", "TIMESTAMP", time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)},
		{"xf.dt.extract", "", "DATE '2024-02-29'", "BIGINT", int64(29)},
		{"xf.dt.extract", `,"unit":"day"`, instant, "BIGINT", int64(31)},
		{"xf.dt.extract", `,"unit":"hour"`, instant, "BIGINT", int64(21)},
		{"xf.dt.extract", `,"unit":"epoch"`, instant, "DOUBLE", -10799.5},
		{"xf.dt.add", "", "DATE '2024-01-31'", "TIMESTAMP", time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.add", `,"amount":-1,"unit":"second"`, stamp, "TIMESTAMP", time.Date(2024, 2, 29, 23, 59, 59, 500000000, time.UTC)},
		{"xf.dt.add", `,"amount":0`, stamp, "TIMESTAMP", time.Date(2024, 3, 1, 0, 0, 0, 500000000, time.UTC)},
		{"xf.dt.add", `,"unit":"month"`, "TIMESTAMPTZ '2024-02-01 00:30:00+03'", "TIMESTAMP WITH TIME ZONE", time.Date(2024, 2, 29, 21, 30, 0, 0, time.UTC)},
		{"xf.dt.tz", `,"timezone":"Europe/Moscow"`, "DATE '2024-01-01'", "TIMESTAMP WITH TIME ZONE", time.Date(2023, 12, 31, 21, 0, 0, 0, time.UTC)},
		{"xf.dt.tz", `,"timezone":"Europe/Moscow"`, "TIMESTAMP '2024-01-01 01:30:00'", "TIMESTAMP WITH TIME ZONE", time.Date(2023, 12, 31, 22, 30, 0, 0, time.UTC)},
		{"xf.dt.tz", `,"timezone":"America/New_York"`, "TIMESTAMPTZ '2024-01-01 01:00:00+00'", "TIMESTAMP", time.Date(2023, 12, 31, 20, 0, 0, 0, time.UTC)},
		{"xf.dt.bin", "", "TIMESTAMP '1970-01-01 00:05:00'", "TIMESTAMP", time.Unix(300, 0).UTC()},
		{"xf.dt.bin", `,"unit":"hour","count":7`, "DATE '1970-01-02'", "TIMESTAMP", time.Date(1970, 1, 1, 21, 0, 0, 0, time.UTC)},
		{"xf.dt.bin", `,"unit":"day","count":2`, instant, "TIMESTAMP", time.Date(1969, 12, 30, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.bin", `,"unit":"second","count":1`, stamp, "TIMESTAMP", time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.trunc", "", stamp, "TIMESTAMP", time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.trunc", `,"unit":"week"`, "DATE '2021-01-01'", "TIMESTAMP", time.Date(2020, 12, 28, 0, 0, 0, 0, time.UTC)},
		{"xf.dt.trunc", `,"unit":"month"`, "TIMESTAMPTZ '2024-02-01 00:30:00+03'", "TIMESTAMP WITH TIME ZONE", time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		snap := fieldSnapshot(
			tc.component,
			`{"table":"orders","column":"created"`+tc.options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT "+tc.input+" AS created",
		)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(created), created FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		preview, err := r.Preview(ctx, snap, "fields")
		require.NoError(t, err)
		require.Equal(t, [][]any{{tc.want}}, preview.Tables[1].Rows)

		run, err := r.Run(ctx, snap)
		require.NoError(t, err)
		require.Equal(
			t,
			[][]any{{tc.sqlType, tc.want}},
			run.FinalTables["next"].Rows,
		)
	}
}

// @D11.17.1 № 037.
func TestRoundDecimal(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.num.round",
		`{"table":"orders","column":"v","decimals":2.0}`,
	)

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"orders",
		"SELECT * FROM (VALUES (1.005::DECIMAL(20,3)), (8.325), (9007199254740993.255), (NULL)) t(v)",
	)
	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(v), v::VARCHAR FROM result",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

	preview, err := r.Preview(ctx, snap, "fields")
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{"1.01"}, {"8.33"}, {"9007199254740993.26"}, {nil}},
		preview.Tables[1].Rows,
	)

	run, err := r.Run(ctx, snap)
	require.NoError(t, err)
	require.Equal(
		t,
		preview.Tables[1].Rows,
		run.Nodes["fields"].Tables["result"].Rows,
	)
	require.Equal(t, [][]any{
		{"DECIMAL(20,2)", "1.01"},
		{"DECIMAL(20,2)", "8.33"},
		{"DECIMAL(20,2)", "9007199254740993.26"},
		{"DECIMAL(20,2)", nil},
	}, run.FinalTables["next"].Rows)
}

// @D11.16.4 № 037.
func TestDateDiff(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.dt.diff",
		`{"table":"tickets","start_column":"opened","end_column":"closed"}`,
	)

	snap.DSL.Nodes[0] = sqlNode("src", "tickets", `SELECT * FROM (VALUES
		(DATE '2024-01-01', DATE '2024-01-11'),
		(DATE '2024-01-11', DATE '2024-01-01'),
		(DATE '2024-01-01', DATE '2024-01-01'),
		(NULL, DATE '2024-01-11'),
		(DATE '2024-01-01', NULL)) t(opened,closed)`)
	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(first(date_diff)) FROM result",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

	preview, err := r.Preview(ctx, snap, "fields")
	require.NoError(t, err)

	run, err := r.Run(ctx, snap)
	require.NoError(t, err)

	in := run.Nodes["src"].Tables["tickets"]
	out := run.Nodes["fields"].Tables["result"]
	require.Equal(t, out.Columns, preview.Tables[1].Columns)
	require.Equal(t, out.Rows, preview.Tables[1].Rows)
	require.Equal(t, in.Columns, out.Columns[:2])
	require.Equal(t, "date_diff", out.Columns[2].Name)
	require.Equal(t, "BIGINT", run.FinalTables["next"].Rows[0][0])
	require.Len(t, out.Rows, 5)

	for i, want := range []any{int64(10), int64(-10), int64(0), nil, nil} {
		require.Equal(t, in.Rows[i], out.Rows[i][:2])
		require.Equal(t, want, out.Rows[i][2])
	}
}

// @D11.17.2 № 037.
func TestModDecimal(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := runner(t, pipeline.Config{}, nil)

	const round = `,"on_precision_loss":"round"`

	for _, tc := range []struct {
		input, divisor, mode, sqlType, want string
	}{
		{"9007199254740993::BIGINT", "2", "", "DECIMAL(38,0)", "1"},
		{"(-9223372036854775808)::BIGINT", "-1", "", "DECIMAL(38,0)", "0"},
		{"7::UBIGINT", "2.5", "", "DECIMAL(38,1)", "2.0"},
		{"1.25", "0.1", "", "DECIMAL(38,2)", "0.05"},
		{"7::DECIMAL(38,0)", "+002.00", "", "DECIMAL(38,0)", "1"},
		{"7::DECIMAL(38,0)", "-2.5", round, "DECIMAL(38,0)", "1"},
		{"7::DECIMAL(38,0)", "2.5", round, "DECIMAL(38,0)", "1"},
		{"7::DECIMAL(38,1)", "2.55", round, "DECIMAL(38,1)", "1.8"},
		{"-7.55::DECIMAL(38,2)", "1000000000000000000000000000000000000", round, "DECIMAL(38,1)", "-7.6"},
		{"'-170141183460469231731687303715884105728'::HUGEINT", "-3", "", "DECIMAL(38,0)", "-2"},
		{"'340282366920938463463374607431768211455'::UHUGEINT", strings.Repeat("9", 38), "", "DECIMAL(38,0)", "40282366920938463463374607431768211458"},
	} {
		snap := fieldSnapshot(
			"xf.num.mod",
			`{"table":"orders","column":"v","divisor":"`+tc.divisor+`"`+tc.mode+`}`,
		)

		checkDecimalResult(t, r, snap, tc.input, tc.sqlType, tc.want)
	}

	for _, tc := range []struct{ divisor, mode, code string }{
		{"2.5", "", "precision_loss"},
		{"2.5", `,"on_precision_loss":"stop"`, "precision_loss"},
		{"0.4", round, "zero_divisor"},
	} {
		snap := fieldSnapshot(
			"xf.num.mod",
			`{"table":"orders","column":"v","divisor":"`+tc.divisor+`"`+tc.mode+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 7::DECIMAL(38,0) AS v WHERE FALSE",
		)
		require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

		_, previewErr := r.Preview(ctx, snap, "fields")
		_, runErr := r.Run(ctx, snap)

		for _, err := range []error{previewErr, runErr} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, tc.code, failure.Code)
		}
	}
}

// @D11.17.3 № 037.
func TestAbsDecimal(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		input, sqlType, want string
	}{
		{"(-2147483648)::INTEGER", "DECIMAL(38,0)", "2147483648"},
		{"(-9223372036854775808)::BIGINT", "DECIMAL(38,0)", "9223372036854775808"},
		{"9007199254740993::UBIGINT", "DECIMAL(38,0)", "9007199254740993"},
		{"99999999999999999999999999999999999999::UHUGEINT", "DECIMAL(38,0)", strings.Repeat("9", 38)},
		{"-9007199254740993.25::DECIMAL(18,2)", "DECIMAL(18,2)", "9007199254740993.25"},
	} {
		snap := fieldSnapshot("xf.num.abs", `{"table":"orders","column":"v"}`)
		checkDecimalResult(t, r, snap, tc.input, tc.sqlType, tc.want)
	}
}

func checkDecimalResult(
	t *testing.T, r *pipeline.Runner, snap pipeline.Snapshot,
	input, sqlType, want string,
) {
	t.Helper()

	ctx := t.Context()

	snap.DSL.Nodes[0] = sqlNode("src", "orders", "SELECT "+input+" AS v")
	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(v), v::VARCHAR FROM result",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(ctx, nil, nil))

	preview, err := r.Preview(ctx, snap, "fields")
	require.NoError(t, err, input)
	require.Equal(t, [][]any{{want}}, preview.Tables[1].Rows, input)

	run, err := r.Run(ctx, snap)
	require.NoError(t, err, input)
	require.Equal(
		t,
		preview.Tables[1].Rows,
		run.Nodes["fields"].Tables["result"].Rows,
	)
	require.Equal(t, [][]any{{sqlType, want}}, run.FinalTables["next"].Rows)
}
