package document

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

// @E05 №138.
func TestE05TableTotalScope(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "paid", Type: table.Integer}},
		Rows:    [][]any{{220}, {312}, {225}, {386}, {210}, {220}, {272}},
	}
	options := layout.TableOptions{
		Sort:   []layout.Sort{{Field: "paid", Desc: true}},
		Limit:  new(3),
		Totals: map[string]string{"paid": "sum"},
	}
	doc, err := resolveTableDocument(t.Context(), source, options)
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Equal(t, []any{386, 312, 272}, cellValues(view.Cells))
	require.Equal(t, int64(1845), view.Totals["paid"].Raw)
	require.Equal(t, "показано 3 из 7", view.LimitNote)
	require.Equal(t, "Итого по 7 строкам", view.TotalLabel)

	options.Limit = nil
	for n, label := range map[int]string{0: "Итого по 0 строкам", 1: "Итого по 1 строке", 7: "Итого по 7 строкам"} {
		input := source

		input.Rows = source.Rows[:n]

		doc, err := resolveTableDocument(t.Context(), input, options)
		require.NoError(t, err)

		view := doc.Tabs[0].Rows[0].Blocks[0].Table
		require.Equal(t, label, view.TotalLabel)
		require.Empty(t, view.LimitNote)
	}
}

func TestTableRowLimit(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    make([][]any, 10010),
	}
	for i := range source.Rows {
		source.Rows[i] = []any{i}
	}

	for _, test := range []struct {
		name  string
		rows  int
		limit *int
		shown int
		note  string
	}{
		{"default", 2500, nil, 1000, "показано 1000 из 2500"},
		{"zero", 2500, new(0), 0, "показано 0 из 2500"},
		{"maximum", 10010, new(10001), 10000, "показано 10000 из 10010"},
		{"all", 4, nil, 4, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := source

			input.Rows = source.Rows[:test.rows]

			doc, err := resolveTableDocument(
				t.Context(),
				input,
				layout.TableOptions{Limit: test.limit},
			)
			require.NoError(t, err)

			view := doc.Tabs[0].Rows[0].Blocks[0].Table

			require.Equal(t, test.shown, view.Shown)
			require.Equal(t, test.rows, view.Total)
			require.Equal(t, test.note, view.LimitNote)
			require.Len(t, view.Cells, test.shown)
			require.Len(t, view.AllCells, test.rows)
			require.Equal(t, test.rows-1, view.AllCells[test.rows-1][0].Raw)

			if test.shown > 0 {
				require.Same(t, &view.AllCells[0][0], &view.Cells[0][0])
			}
		})
	}
}

func TestTableGroupingAndTotals(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{
			{Name: "region", Type: table.String},
			{Name: "amount", Type: table.Integer},
			{Name: "priority", Type: table.Integer},
			{Name: "label", Type: table.String},
		},
		Rows: [][]any{
			{"А", 2, 1, "first"},
			{"Б", 3, 0, nil},
			{"А", 1, 0, "second"},
			{"А", 0, 0, "third"},
			{"А", nil, 0, "fourth"},
			{"А", 0, 4, "fifth"},
		},
	}

	amount := layout.Column{
		Field: "amount",

		Prefix: "Σ ",
	}

	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Columns: []layout.Column{
			{Field: "label"},
			amount,
		},
		GroupBy: "region",
		Sort: []layout.Sort{
			{Field: "priority"},
			{Field: "amount", Desc: true},
		},
		Totals: map[string]string{
			"amount":   "avg",
			"label":    "count",
			"priority": "sum",
			"region":   "min",
		},
		Limit: new(2),
	})
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Equal(t, "label", view.Columns[0].Field)
	require.Equal(t, "amount", view.Columns[1].Field)
	require.Equal(
		t,
		[]string{"Б", "А"},
		[]string{view.Groups[0].Title, view.Groups[1].Title},
	)
	require.Equal(
		t,
		[]any{nil, "second", "third", "fourth", "first", "fifth"},
		cellValues(view.AllCells),
	)
	require.Equal(t, []any{nil}, cellValues(view.Groups[0].Cells))
	require.Equal(t, []any{"second"}, cellValues(view.Groups[1].Cells))
	require.Equal(
		t,
		[]any{"second", "third", "fourth", "first", "fifth"},
		cellValues(view.Groups[1].AllCells),
	)
	require.Equal(t, "Итого по 5 строкам", view.Groups[1].TotalLabel)
	require.Equal(t, "Итого по 6 строкам", view.TotalLabel)
	require.Equal(t, int64(5), view.Totals["label"].Raw)
	require.Equal(t, int64(5), view.Totals["priority"].Raw)
	require.Equal(t, "А", view.Totals["region"].Raw)
	require.InDelta(t, 1.2, view.Totals["amount"].Raw, 1e-12)
	require.InDelta(t, .75, view.Groups[1].Totals["amount"].Raw, 1e-12)
	require.Equal(t, "Σ 0,75", view.Groups[1].Totals["amount"].Text)
	require.Equal(t, 1, view.Cells[1][1].Raw)
	require.Equal(t, "Σ 1", view.Cells[1][1].Text)
	require.Equal(t, `"Σ "#,##0`, view.Cells[1][1].NumFmt)
	require.Equal(t, []any{"А", 2, 1, "first"}, source.Rows[0])
	require.Equal(t, []any{"Б", 3, 0, nil}, source.Rows[1])
}

func TestTableTypedGroupsAndSort(t *testing.T) {
	instant := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	source := table.Table{
		Columns: []table.Column{
			{Name: "at", Type: table.DateTime},
			{Name: "id", Type: table.Integer},
		},
		Rows: [][]any{
			{instant, int64(9007199254740993)},
			{
				instant.In(time.FixedZone("MSK", 3*3600)),
				int64(9007199254740992),
			},
			{instant, int64(9007199254740992)},
		},
	}
	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		GroupBy: "at", Sort: []layout.Sort{{Field: "id"}},
		Totals: map[string]string{"id": "max"},
	})
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Len(t, view.Groups, 1)
	require.Equal(t, "13.12.2026 15:00", view.Groups[0].Title)
	require.Equal(t, source.Rows[1][0], view.Cells[0][0].Raw)
	require.Equal(t, int64(9007199254740993), view.Totals["id"].Raw)
}

func TestTableInvalidColumnReferences(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
	}

	for name, options := range map[string]layout.TableOptions{
		"columns": {Columns: []layout.Column{{Field: "private-name"}}},
		"sort":    {Sort: []layout.Sort{{Field: "private-name"}}},
		"group":   {GroupBy: "private-name"},
		"totals":  {Totals: map[string]string{"private-name": "sum"}},
	} {
		t.Run(name, func(t *testing.T) {
			doc, err := resolveTableDocument(t.Context(), source, options)
			require.Nil(t, doc)

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, RenderFailed, failure.Code)
			require.Equal(
				t,
				"/nodes/2/properties/layout/rows/0/blocks/0",
				failure.Path,
			)
			require.NotContains(t, failure.Message, "private-name")
		})
	}
}

func TestTableIncompatibleFormat(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    [][]any{{17}},
	}
	column := layout.Column{
		Field: "amount",

		Kind: format.Date,
	}

	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Columns: []layout.Column{column},
	})
	require.Nil(t, doc)

	var failure BlockError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, RenderFailed, failure.Code)
	require.Equal(t, "/nodes/2/properties/layout/rows/0/blocks/0", failure.Path)
}

func resolveTableDocument(
	ctx context.Context,
	data table.Table,
	options layout.TableOptions,
) (*Doc, error) {
	input := layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
		{Type: layout.BlockTypeTable, Table: "data", TableOptions: options},
	}}}}

	return Resolve(
		ctx,
		map[string]table.Table{"data": data},
		input,
		PageContext{NodeIndex: 2},
	)
}

func cellValues(rows [][]Cell) []any {
	values := make([]any, len(rows))
	for i, row := range rows {
		values[i] = row[0].Raw
	}

	return values
}
