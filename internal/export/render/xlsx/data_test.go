package xlsx

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestRenderStreamsUsedSources(t *testing.T) {
	t.Parallel()

	prefix := strings.Repeat("Д", excelize.MaxSheetNameLength)
	first, second := prefix+"1", prefix+"2"
	definition, sources := dataFixture(first, second)
	loc := time.FixedZone("report", 2*int(time.Hour/time.Second))
	page := document.PageContext{Location: loc}

	doc, err := document.Resolve(t.Context(), sources, definition, page)
	require.NoError(t, err)

	data, err := Render(t.Context(), doc, definition, sources, loc)
	require.NoError(t, err)

	book, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	suffixed := strings.Repeat("Д", excelize.MaxSheetNameLength-2) + "_2"
	require.Equal(
		t,
		[]string{reportSheet, prefix, suffixed, "Тренд", "График"},
		book.GetSheetList(),
	)
	requireCell(t, book, "A2", "29,999")
	requireCell(t, book, "A1002", "показано 1000 из 30000")

	assertDataSheet(t, book, prefix)

	for _, sheet := range []string{suffixed, "Тренд", "График"} {
		tables, err := book.GetTables(sheet)
		require.NoError(t, err)
		require.Len(t, tables, 1)
	}
}

func dataFixture(first, second string) (layout.Layout, map[string]table.Table) {
	stamp := time.Date(2026, 12, 12, 22, 30, 0, 0, time.UTC)
	rows := make([][]any, 30000)
	longText := strings.Repeat("x", 560)

	for i := range rows {
		rows[i] = []any{int64(i), 1500.5, longText, true, stamp, -6 * time.Hour}
	}

	rows[0][2] = "=1+1"

	columns := []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: "ID", Type: table.Number},
		{Name: "", Type: table.String},
		{Name: "Активен", Type: table.Boolean},
		{Name: "Дата", Type: table.DateTime},
		{Name: "Длительность", Type: table.Duration},
	}
	metric := table.Table{
		Columns: []table.Column{{Name: "value", Type: table.Number}},
		Rows:    [][]any{{50.0}},
	}
	trend := table.Table{
		Columns: []table.Column{
			{Name: "x", Type: table.Integer},
			{Name: "y", Type: table.Integer},
		},
		Rows: [][]any{{1, 5}, {2, 4}},
	}
	tableOptions := layout.TableOptions{
		Columns: []layout.Column{{Field: "id"}}, Limit: new(1000),
		Sort: []layout.Sort{{Field: "id", Desc: true}},
	}
	metricOptions := layout.MetricOptions{
		Field: "value",
		Spark: &layout.Spark{Table: "Тренд", X: "x", Y: "y"},
	}
	chartOptions := layout.ChartOptions{
		Kind:       layout.ChartKindGauge,
		Value:      "value",
		Min:        new(0.0),
		Max:        new(100.0),
		Thresholds: []layout.Threshold{{To: 100, Color: "blue"}},
	}

	definition := layout.Layout{Rows: []layout.Row{
		{Blocks: []layout.Block{
			{
				ID:           "sales",
				Type:         layout.BlockTypeTable,
				Width:        12,
				Table:        first,
				TableOptions: tableOptions,
			},
		}},
		{Blocks: []layout.Block{
			{
				ID:            "metric",
				Type:          layout.BlockTypeMetric,
				Width:         6,
				Table:         second,
				MetricOptions: metricOptions,
			},
			{
				ID:           "chart",
				Type:         layout.BlockTypeChart,
				Width:        6,
				Table:        "График",
				ChartOptions: chartOptions,
			},
		}},
		{
			Blocks: []layout.Block{
				{
					ID:    "again",
					Type:  layout.BlockTypeTable,
					Width: 12,
					Table: second,
				},
			},
		},
	}}

	return definition, map[string]table.Table{
		first: {
			Columns: columns,
			Rows:    rows,
		},
		second:   metric,
		"Тренд":  trend,
		"График": metric,
		"Unused": metric,
	}
}

func assertDataSheet(t *testing.T, book *excelize.File, sheet string) {
	t.Helper()

	tables, err := book.GetTables(sheet)
	require.NoError(t, err)
	require.Len(t, tables, 1)
	require.Equal(t, "A1:F30001", tables[0].Range)

	meta, ok := book.Pkg.Load("xl/tables/table1.xml")
	require.True(t, ok)

	metadata, ok := meta.([]byte)
	require.True(t, ok)
	require.Contains(t, string(metadata), `<autoFilter ref="A1:F30001">`)

	merges, err := book.GetMergeCells(sheet)
	require.NoError(t, err)
	require.Empty(t, merges)

	rows, err := book.GetRows(sheet, excelize.Options{RawCellValue: true})
	require.NoError(t, err)
	require.Len(t, rows, 30001)
	require.Equal(
		t,
		[]string{"id", "ID_2", "Column3", "Активен", "Дата", "Длительность"},
		rows[0],
	)
	require.Equal(t, "0", rows[1][0])
	require.Equal(t, "29999", rows[30000][0])
	require.Equal(t, "1500.5", rows[1][1])
	require.Equal(t, "=1+1", rows[1][2])
	require.Equal(t, "-0.25", rows[1][5])

	formula, err := book.GetCellFormula(sheet, "C2")
	require.NoError(t, err)
	require.Empty(t, formula)

	kind, err := book.GetCellType(sheet, "D2")
	require.NoError(t, err)
	require.Equal(t, excelize.CellTypeBool, kind)

	localDate, err := book.GetCellValue(sheet, "E2")
	require.NoError(t, err)
	require.Equal(t, "13.12.2026 00:30", localDate)

	id, err := book.GetCellStyle(sheet, "B2")
	require.NoError(t, err)

	last, err := book.GetCellStyle(sheet, "B30001")
	require.NoError(t, err)
	require.Equal(t, id, last)

	style, err := book.GetStyle(id)
	require.NoError(t, err)
	require.NotNil(t, style.CustomNumFmt)
	require.Equal(
		t,
		format.ExcelNumFmt(format.Spec{Kind: format.Number}),
		*style.CustomNumFmt,
	)
}

func TestDataHeaderLengthAndUniqueness(t *testing.T) {
	t.Parallel()

	prefix := strings.Repeat("Я", tableHeaderLength)
	headers := dataHeaders(
		[]table.Column{{Name: prefix + "1"}, {Name: prefix + "2"}},
	)

	require.Equal(
		t,
		[]any{prefix, strings.Repeat("Я", tableHeaderLength-2) + "_2"},
		headers,
	)
}

func TestDataSheetRejectsOverlongSourceCell(t *testing.T) {
	t.Parallel()

	source := table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.Integer},
			{Name: "text", Type: table.String},
		},
		Rows: [][]any{{10, strings.Repeat("x", excelize.TotalCellChars+1)}},
	}
	options := layout.MetricOptions{Field: "amount"}
	definition := layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{{
		ID: "metric", Type: layout.BlockTypeMetric, Width: 12, Table: "source",
		MetricOptions: options,
	}}}}}
	sources := map[string]table.Table{"source": source}
	doc, err := document.Resolve(
		t.Context(),
		sources,
		definition,
		document.PageContext{},
	)
	require.NoError(t, err)

	_, err = Render(t.Context(), doc, definition, sources, nil)
	require.ErrorIs(t, err, excelize.ErrCellCharsLength)
}
