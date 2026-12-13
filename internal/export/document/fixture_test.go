package document

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestResolveSalesFixture(t *testing.T) {
	properties, err := os.ReadFile("../testdata/fixtures/sales-report.json")
	require.NoError(t, err)

	input, err := os.ReadFile("../testdata/fixtures/sales-tables.json")
	require.NoError(t, err)

	var tables map[string]table.Table

	require.NoError(t, json.Unmarshal(input, &tables))
	require.Empty(
		t,
		layout.Validate(properties, slices.Sorted(maps.Keys(tables))),
	)

	var report layout.Report

	require.NoError(t, json.Unmarshal(properties, &report))

	doc, err := Resolve(
		t.Context(),
		tables,
		report.Layout,
		PageContext{Title: report.Title},
	)
	require.NoError(t, err)
	require.Equal(t, "Продажи за три дня", doc.Page.Header)
	require.Equal(t, "Дней в отчёте: 3", doc.Page.Footer)
	require.Len(t, doc.Tabs, 2)

	summary := doc.Tabs[0].Rows
	require.Equal(t, doc.Page.Header, summary[0].Blocks[0].Heading.Text)
	require.NotNil(t, summary[2].Blocks[0].Divider)
	require.Equal(t, "**Всего записей:** 4", summary[3].Blocks[0].Text.Text)

	metric := summary[1].Blocks[0].Metric
	require.Equal(t, "300 ₽", metric.Value.Text)
	require.Equal(t, "+20 %", metric.Delta.Relative.Text)
	require.Len(t, metric.Spark.Points, 3)

	chart := summary[1].Blocks[1].Chart
	require.Equal(t, layout.ChartKindLine, chart.Kind)
	require.Equal(t, []any{"Пн", "Вт", "Ср"}, chart.Categories)
	require.InDelta(t, 120, chart.Series[0].Points[2].Y, 1e-12)

	regions := doc.Tabs[1].Rows[0].Blocks[0].Table
	require.Equal(t, "показано 3 из 4", regions.LimitNote)
	require.Len(t, regions.AllCells, 4)
	require.Equal(t, "Север", regions.Groups[0].Title)
	require.Equal(t, "120 ₽", regions.Groups[1].Totals["revenue"].Text)
	require.Equal(t, "300 ₽", regions.Totals["revenue"].Text)
	require.True(t, regions.Cells[0][1].Style.Bold)
	require.NotEmpty(t, regions.Cells[1][1].Style.BG)
	require.NotNil(t, regions.Cells[0][1].Bar)
	require.InDelta(t, 1, *regions.Cells[0][1].Bar, 1e-12)
}
