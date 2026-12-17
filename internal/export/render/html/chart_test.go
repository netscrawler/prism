package html

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestChartOptionsGolden(t *testing.T) {
	doc := resolveCharts(t)

	var got bytes.Buffer

	got.WriteString("{\n")

	count := 0
	for _, row := range doc.Tabs[0].Rows {
		for _, block := range row.Blocks {
			value, err := json.Marshal(chartOption(block.Chart))
			require.NoError(t, err)

			if count != 0 {
				got.WriteString(",\n")
			}

			got.WriteString("  " + strconv.Quote(block.ID) + ": ")
			got.Write(value)

			count++
		}
	}

	got.WriteString("\n}\n")
	require.Equal(t, len(chartBuilders), count)

	const path = "testdata/chart-options.json"

	if os.Getenv("UPDATE_CHART_OPTIONS") != "" {
		require.NoError(t, os.WriteFile(path, got.Bytes(), 0o600))
	}

	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), got.String())
}

func TestChartPercentFromLayout(t *testing.T) {
	block := resolveCharts(t).Tabs[0].Rows[0].Blocks[0]
	options := chartOption(block.Chart)
	want := chartFormat(format.Spec{Kind: format.Percent})
	require.Equal(t, want, options["yAxis"].([]option)[0]["fmt"])
	require.Equal(t, want, options["series"].([]option)[0]["fmt"])
	require.Equal(
		t,
		"25 %",
		format.FormatValue(0.25, block.Chart.Series[0].Format, nil),
	)
}

func TestStackedTimeKeepsDuplicateDatesAndGaps(t *testing.T) {
	first, second := time.UnixMilli(1000), time.UnixMilli(2000)
	view := &document.ChartView{
		Kind: layout.ChartKindArea, XType: axisTime, Stacked: true,
		Series: []document.Series{
			{Points: []document.ChartPoint{{X: first, Y: 1}, {X: first, Y: 2}}},
			{
				Points: []document.ChartPoint{
					{X: second, Y: 3},
					{X: first, Y: 4},
				},
			},
		},
	}
	series, ok := chartOption(view)[seriesField].([]option)
	require.True(t, ok)
	require.Equal(
		t,
		[][]any{{int64(1000), 1}, {int64(1000), 2}, {int64(2000), nil}},
		series[0][dataField],
	)
	require.Equal(
		t,
		[][]any{{int64(1000), 4}, {int64(1000), nil}, {int64(2000), 3}},
		series[1][dataField],
	)
}

func TestSankeyKeepsDistinctValuesWithTheSameLabel(t *testing.T) {
	view := &document.ChartView{
		Kind: layout.ChartKindSankey,
		Series: []document.Series{{Points: []document.ChartPoint{
			{Source: 1, Target: "1", Value: 2},
		}}},
	}
	series, ok := chartOption(view)[seriesField].([]option)
	require.True(t, ok)

	nodes, ok := series[0][dataField].([]option)
	require.True(t, ok)
	require.Len(t, nodes, 2)
	require.Equal(t, nodes[0][nameField], nodes[1][nameField])
	require.NotEqual(t, nodes[0]["id"], nodes[1]["id"])
}

func resolveCharts(t *testing.T, clickable ...string) *document.Doc {
	t.Helper()

	properties, err := os.ReadFile("../../layout/testdata/valid/charts.json")
	require.NoError(t, err)
	require.Empty(t, layout.Validate(properties, []string{"data", "single"}))

	var report layout.Report

	require.NoError(t, json.Unmarshal(properties, &report))

	day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	input := table.Table{
		Columns: []table.Column{
			{Name: "day", Type: table.DateTime},
			{Name: "region", Type: table.String},
			{Name: "country", Type: table.String},
			{Name: "revenue", Type: table.Number},
			{Name: "orders", Type: table.Integer},
		},
		Rows: [][]any{
			{day, "Север", "Россия", 0.25, 30},
			{day.AddDate(0, 0, 1), "Центр", "Россия", 0.40, 100},
			{day.AddDate(0, 0, 3), "Юг", "Беларусь", 0.35, 40},
		},
	}
	single := input

	single.Rows = single.Rows[1:2]

	resolve := document.Resolve
	if len(clickable) != 0 {
		resolve = document.ResolveDashboard

		for _, row := range report.Layout.Rows {
			for i := range row.Blocks {
				block := &row.Blocks[i]
				if slices.Contains(clickable, block.ID) {
					block.OnClick = &layout.OnClick{
						Action: "filter",
						Param:  "region",
						Field:  "region",
					}
				}
			}
		}
	}

	doc, err := resolve(
		t.Context(),
		map[string]table.Table{"data": input, "single": single},
		report.Layout,
		document.PageContext{
			Title:    report.Title,
			Location: time.FixedZone("report", 2*60*60),
		},
	)
	require.NoError(t, err)

	return doc
}
