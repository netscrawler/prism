package xlsx

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestNativeChartWorkbook(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)

	const sourceName = "Данные 'тест"

	source := table.Table{
		Columns: []table.Column{
			{Name: "day", Type: table.Date},
			{Name: "label", Type: table.String},
			{Name: "first", Type: table.Number},
			{Name: "second", Type: table.Number},
			{Name: "size", Type: table.Integer},
		},
		Rows: [][]any{
			{day, "январь", .2, .7, 0},
			{day.AddDate(0, 0, 4), "февраль", .3, .5, 2},
			{day, "январь", .4, .6, 3},
		},
	}
	wide := []layout.Series{
		{Field: "first", Title: "Первая", Color: "blue"},
		{Field: "second", Title: "Вторая", Color: "green"},
	}
	combo := []layout.Series{
		{
			Field: "second",
			Title: "Правая",
			Color: "green",
			As:    "line",
			Axis:  "right",
		},
		{
			Field: "first",
			Title: "Левая",
			Color: "blue",
			As:    "bar",
			Axis:  "left",
		},
		{
			Field: "first",
			Title: "Линия",
			Color: "amber",
			As:    "line",
			Axis:  "left",
		},
	}
	options := []layout.ChartOptions{
		{
			Kind:       layout.ChartKindLine,
			X:          "day",
			Series:     wide,
			Stacked:    true,
			Horizontal: true,
		},
		{
			Kind:       layout.ChartKindArea,
			X:          "label",
			Series:     wide,
			Stacked:    true,
			Horizontal: true,
		},
		{
			Kind:       layout.ChartKindBar,
			X:          "label",
			Series:     wide,
			Stacked:    true,
			Horizontal: true,
		},
		{Kind: layout.ChartKindCombo, X: "label", Series: combo},
		{Kind: layout.ChartKindScatter, X: "label", Y: "first"},
		{Kind: layout.ChartKindBubble, X: "day", Y: "first", Size: "size"},
		{Kind: layout.ChartKindPie, Value: "first"},
		{Kind: layout.ChartKindDoughnut, Value: "first"},
		{Kind: layout.ChartKindRadar, Series: wide},
	}
	definition := layout.Layout{}

	for _, option := range options {
		option.Height = "s"
		option.Legend = "bottom"
		option.Formats = map[string]format.Spec{"first": {Kind: format.Percent}}
		definition.Rows = append(
			definition.Rows,
			layout.Row{Blocks: []layout.Block{
				{
					ID:    "heading",
					Type:  layout.BlockTypeHeading,
					Width: 4,
					Text:  "Слева",
				},
				{
					ID:           string(option.Kind),
					Type:         layout.BlockTypeChart,
					Width:        8,
					Title:        "Заголовок " + string(option.Kind),
					Table:        sourceName,
					Label:        "label",
					ChartOptions: option,
				},
			}},
		)
	}

	definition.Rows[0].Blocks[1].HeightPX = 257

	tables := map[string]table.Table{sourceName: source}
	doc, err := document.Resolve(
		t.Context(),
		tables,
		definition,
		document.PageContext{},
	)
	require.NoError(t, err)

	result, err := Render(t.Context(), doc, definition, tables, nil)
	require.NoError(t, err)

	book, err := excelize.OpenReader(bytes.NewReader(result))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	for i, typ := range []string{"lineChart", "areaChart", "barChart", "barChart", "scatterChart", "bubbleChart", "pieChart", "doughnutChart", "radarChart"} {
		checkNativeChart(t, book, i, typ, string(options[i].Kind), sourceName)
	}

	line := chartPart(t, book, 1)
	require.Contains(t, line, `<grouping val="stacked"></grouping>`)
	require.Contains(t, line, "<dateAx>")
	require.Contains(t, line, "<numRef><f>")

	area := chartPart(t, book, 2)
	require.Contains(t, area, `<grouping val="stacked"></grouping>`)

	bar := chartPart(t, book, 3)
	require.Contains(t, bar, `<grouping val="stacked"></grouping>`)
	require.Contains(t, bar, `<barDir val="bar"></barDir>`)
	require.Contains(
		t,
		bar,
		`formatCode="#,##0&#34; &#34;%" sourceLinked="false"`,
	)
	require.Less(
		t,
		strings.Index(bar, `val="1D4ED8"`),
		strings.Index(bar, `val="136732"`),
	)

	mixed := chartPart(t, book, 4)
	require.Contains(t, mixed, "<lineChart>")
	require.Contains(t, mixed, `<axId val="100000004"></axId>`)
	require.Contains(t, mixed, `<axPos val="r"></axPos>`)
	require.Contains(t, mixed, `<idx val="0"></idx><order val="0"></order>`)
	require.Contains(t, mixed, `<idx val="1"></idx><order val="1"></order>`)

	for _, index := range []int{5, 6} {
		require.Contains(t, chartPart(t, book, index), "<xVal><numRef>")
	}

	require.Contains(t, chartPart(t, book, 6), "<bubbleSize><numRef>")
	require.Contains(t, chartPart(t, book, 7), "<dPt><idx val=\"1\">")

	dataTables, err := book.GetTables(sourceName)
	require.NoError(t, err)
	require.Len(t, dataTables, 1)
	require.Equal(t, "A1:E4", dataTables[0].Range)

	visible, err := book.GetColVisible(sourceName, "F")
	require.NoError(t, err)
	require.False(t, visible)

	assertChartAxisLabels(t, book, sourceName)
	assertChartDrawing(t, book)
}

func assertChartAxisLabels(t *testing.T, book *excelize.File, sheet string) {
	t.Helper()

	rows, err := book.GetRows(sheet, excelize.Options{RawCellValue: true})
	require.NoError(t, err)

	index := slices.Index(rows[0], "scatter — номер X")
	require.Positive(t, index)
	require.Equal(t, "scatter — подпись X", rows[0][index+1])
	require.Equal(t, []string{"1", "январь"}, rows[1][index:index+2])
	require.Equal(t, []string{"2", "февраль"}, rows[2][index:index+2])
	require.Empty(t, rows[3][index])
	require.Empty(t, rows[3][index+1])

	for _, column := range []int{index + 1, index + 2} {
		name, err := excelize.ColumnNumberToName(column)
		require.NoError(t, err)

		visible, err := book.GetColVisible(sheet, name)
		require.NoError(t, err)
		require.True(t, visible)
	}
}

func chartPart(t *testing.T, book *excelize.File, index int) string {
	t.Helper()

	chart, exists := book.Pkg.Load(
		"xl/charts/chart" + strconv.Itoa(index) + ".xml",
	)
	require.True(t, exists)

	raw, ok := chart.([]byte)
	require.True(t, ok)

	return string(raw)
}

func checkNativeChart(
	t *testing.T,
	book *excelize.File,
	i int,
	typ, kind, sourceName string,
) {
	t.Helper()

	raw := chartPart(t, book, i+1)
	require.Contains(t, raw, "<"+typ+">")
	require.Contains(t, raw, "Заголовок "+kind)
	require.Contains(t, raw, `<legendPos val="b"></legendPos>`)

	var chart struct {
		Chart struct {
			Plot struct {
				Graphs []struct {
					Series []struct {
						Title struct {
							Formula string `xml:"strRef>f"`
						} `xml:"tx"`
						Values struct {
							Formula string `xml:"numRef>f"`
						} `xml:"val"`
						Y struct {
							Formula string `xml:"numRef>f"`
						} `xml:"yVal"`
					} `xml:"ser"`
				} `xml:",any"`
			} `xml:"plotArea"`
		} `xml:"chart"`
	}

	require.NoError(t, xml.Unmarshal([]byte(raw), &chart))

	found := 0
	prefix := "'" + strings.ReplaceAll(sourceName, "'", "''") + "'!"

	for _, graph := range chart.Chart.Plot.Graphs {
		for _, series := range graph.Series {
			require.True(t, strings.HasPrefix(series.Title.Formula, prefix))
			require.True(
				t,
				strings.HasPrefix(series.Values.Formula, prefix) ||
					strings.HasPrefix(series.Y.Formula, prefix),
			)

			found++
		}
	}

	require.Positive(t, found)
}

func assertChartDrawing(t *testing.T, book *excelize.File) {
	t.Helper()

	entry, ok := book.Pkg.Load("xl/drawings/drawing1.xml")
	require.True(t, ok)

	data, ok := entry.([]byte)
	require.True(t, ok)

	var drawing struct {
		Anchors []struct {
			From struct {
				Col int `xml:"col"`
				Row int `xml:"row"`
			} `xml:"from"`
			To struct {
				Col int `xml:"col"`
				Row int `xml:"row"`
			} `xml:"to"`
		} `xml:"twoCellAnchor"`
	}

	require.NoError(t, xml.Unmarshal(data, &drawing))
	require.Len(t, drawing.Anchors, 9)
	require.Equal(t, 16, drawing.Anchors[0].From.Col)
	require.Zero(t, drawing.Anchors[0].From.Row)
	require.Equal(t, 48, drawing.Anchors[0].To.Col)
	require.Equal(t, 15, drawing.Anchors[0].To.Row)
	require.Equal(t, 16, drawing.Anchors[1].From.Row)
}
