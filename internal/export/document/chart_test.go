package document

import (
	"context"
	"strconv"
	"testing"
	"time"

	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestResolveChartKinds(t *testing.T) {
	day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	source := table.Table{
		Columns: []table.Column{
			{Name: "day", Type: table.Date},
			{Name: "label", Type: table.String},
			{Name: "group", Type: table.String},
			{Name: "amount", Type: table.Number},
			{Name: "other", Type: table.Integer},
		},
		Rows: [][]any{
			{day, "first", "B", 2.5, 2},
			{day, "second", "A", 3.5, 3},
			{day.AddDate(0, 0, 1), "third", "B", 4.5, 4},
		},
	}
	wide := []layout.Series{
		{Field: "amount", Title: "Сумма"},
		{Field: "other", Color: "green"},
	}
	combo := []layout.Series{
		{Field: "amount", Title: "Сумма", As: "bar", Axis: "left"},
		{Field: "other", Color: "green", As: "line", Axis: "right"},
	}

	for _, test := range []struct {
		name      string
		options   layout.ChartOptions
		first     ChartPoint
		xType     string
		seriesLen int
		singleRow bool
	}{
		{"line", layout.ChartOptions{Kind: layout.ChartKindLine, X: "day", Series: wide}, ChartPoint{X: day, Y: 2.5}, "time", 2, false},
		{"area", layout.ChartOptions{Kind: layout.ChartKindArea, X: "day", SplitBy: "group", Value: "amount"}, ChartPoint{X: day, Y: 2.5}, "time", 2, false},
		{"bar", layout.ChartOptions{Kind: layout.ChartKindBar, X: "label", SplitBy: "group", Value: "amount"}, ChartPoint{X: "first", Y: 2.5}, "category", 2, false},
		{"combo", layout.ChartOptions{Kind: layout.ChartKindCombo, X: "day", Series: combo}, ChartPoint{X: day, Y: 2.5}, "time", 2, false},
		{"scatter", layout.ChartOptions{Kind: layout.ChartKindScatter, X: "other", Y: "amount"}, ChartPoint{X: 2, Y: 2.5}, "category", 1, false},
		{"bubble", layout.ChartOptions{Kind: layout.ChartKindBubble, X: "day", Y: "amount", Size: "other", SplitBy: "group"}, ChartPoint{X: day, Y: 2.5, Size: 2}, "time", 2, false},
		{"pie", layout.ChartOptions{Kind: layout.ChartKindPie, Value: "amount"}, ChartPoint{Label: "first", Value: 2.5}, "", 1, false},
		{"doughnut", layout.ChartOptions{Kind: layout.ChartKindDoughnut, Value: "amount"}, ChartPoint{Label: "first", Value: 2.5}, "", 1, false},
		{"funnel", layout.ChartOptions{Kind: layout.ChartKindFunnel, Value: "amount"}, ChartPoint{Label: "first", Value: 2.5}, "", 1, false},
		{"treemap", layout.ChartOptions{Kind: layout.ChartKindTreemap, Value: "amount", Parent: "group"}, ChartPoint{Label: "first", Value: 2.5, Parent: "B"}, "", 1, false},
		{"heatmap", layout.ChartOptions{Kind: layout.ChartKindHeatmap, X: "day", Y: "group", Value: "amount"}, ChartPoint{X: day, Y: "B", Value: 2.5}, "time", 1, false},
		{"gauge", layout.ChartOptions{Kind: layout.ChartKindGauge, Value: "amount", Min: new(0.0), Max: new(10.0), Thresholds: []layout.Threshold{{To: 4, Color: "amber"}}}, ChartPoint{}, "", 0, true},
		{"radar", layout.ChartOptions{Kind: layout.ChartKindRadar, Series: wide}, ChartPoint{Label: "first", Y: 2.5}, "", 2, false},
		{"sankey", layout.ChartOptions{Kind: layout.ChartKindSankey, Source: "group", Target: "label", Value: "amount"}, ChartPoint{Source: "B", Target: "first", Value: 2.5}, "", 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := source
			if test.singleRow {
				input.Rows = input.Rows[:1]
			}

			options := test.options

			options.Height, options.Legend = "m", "top"

			chart, err := resolveChart(
				context.Background(),
				input,
				layout.Block{
					Label: "label", ChartOptions: options,
				},
				nil,
			)
			require.NoError(t, err)
			require.Equal(t, options.Kind, chart.Kind)
			require.Equal(t, "m", chart.Height)
			require.Equal(t, "top", chart.Legend)
			require.Equal(t, test.xType, chart.XType)
			require.Len(t, chart.Series, test.seriesLen)

			if test.singleRow {
				require.Equal(t, &ChartGauge{
					Title:  "amount",
					Value:  2.5,
					Min:    0,
					Max:    10,
					Format: format.Spec{Kind: format.Number},
					Thresholds: []layout.Threshold{
						{To: 4, Color: layout.Palette[7].Hex},
					},
				}, chart.Gauge)

				return
			}

			require.Equal(t, test.first, chart.Series[0].Points[0])
			require.Equal(t, layout.Palette[0].Hex, chart.Series[0].Color)

			if options.SplitBy != "" {
				require.Equal(
					t,
					[]string{"B", "A"},
					[]string{chart.Series[0].Title, chart.Series[1].Title},
				)
				require.Equal(t, layout.Palette[1].Hex, chart.Series[1].Color)
				require.InDelta(t, 4.5, chart.Series[0].Points[1].Y, 1e-12)
			}

			if len(options.Series) != 0 {
				require.Equal(t, "Сумма", chart.Series[0].Title)
				require.Equal(t, "other", chart.Series[1].Title)
				require.Equal(t, layout.Palette[5].Hex, chart.Series[1].Color)
			}

			if options.Kind == layout.ChartKindCombo {
				require.Equal(t, "line", chart.Series[1].As)
				require.Equal(t, "right", chart.Series[1].Axis)
			}
		})
	}
}

func TestResolveChartLimits(t *testing.T) {
	series := make([]layout.Series, maxChartSeries+1)
	for i := range series {
		series[i] = layout.Series{Field: "value"}
	}

	for _, test := range []struct {
		name     string
		rowCount int
		options  layout.ChartOptions
		code     string
	}{
		{"exact points and series", 250, layout.ChartOptions{Series: series[:maxChartSeries]}, ""},
		{"wide points", 251, layout.ChartOptions{Series: series[:maxChartSeries]}, ChartTooLarge},
		{"wide series", 1, layout.ChartOptions{Series: series}, ChartTooLarge},
		{"long points", 5001, layout.ChartOptions{SplitBy: "x", Value: "value"}, ChartTooLarge},
		{"long series", 21, layout.ChartOptions{SplitBy: "x", Value: "value"}, ChartTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := table.Table{
				Columns: []table.Column{
					{Name: "x", Type: table.String},
					{Name: "value", Type: table.Integer},
				},
				Rows: make([][]any, test.rowCount),
			}
			for i := range source.Rows {
				source.Rows[i] = []any{strconv.Itoa(i), i}
			}

			test.options.Kind, test.options.X = layout.ChartKindLine, "x"

			chart, err := resolveChart(
				context.Background(),
				source,
				layout.Block{ChartOptions: test.options},
				nil,
			)

			if test.code == "" {
				require.NoError(t, err)
				require.Len(t, chart.Series, 20)
				require.Len(t, chart.Series[19].Points, 250)

				return
			}

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, test.code, failure.Code)
		})
	}
}

func TestChartSplitTitlesUseReportTimezone(t *testing.T) {
	run := time.Date(2026, 12, 13, 22, 30, 0, 0, time.UTC)
	source := table.Table{
		Columns: []table.Column{
			{Name: "x", Type: table.String},
			{Name: "run", Type: table.DateTime},
			{Name: "value", Type: table.Integer},
		},
		Rows: [][]any{{"A", run, 2}},
	}
	block := layout.Block{
		Kind: layout.ChartKindBar, X: "x", SplitBy: "run", Value: "value",
	}
	chart, err := resolveChart(
		t.Context(),
		source,
		block,
		time.FixedZone("report", 2*3600),
	)
	require.NoError(t, err)
	require.Equal(t, "14.12.2026 00:30", chart.Series[0].Title)
}

func TestResolveChartInvalidInput(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{
			{Name: "text", Type: table.String},
			{Name: "value", Type: table.Integer},
		},
		Rows: [][]any{{"private-cell-value", 2}, {"second", 3}},
	}
	for _, block := range []layout.Block{
		{Kind: layout.ChartKindBar, X: "text", SplitBy: "text", Value: "text"},
		{Kind: layout.ChartKindBubble, X: "text", Y: "value", Size: "text"},
		{Kind: layout.ChartKindPie, Value: "value", Label: "private-name"},
		{Kind: layout.ChartKindGauge, Value: "value", Min: new(0.0), Max: new(3.0)},
		{
			Kind: layout.ChartKindCombo, X: "text",
			Series: []layout.Series{{Field: "value", As: "line"}},
		},
		{
			Kind: layout.ChartKindCombo, X: "text",
			Series: []layout.Series{{Field: "value", As: "line", Axis: "left", Color: "#ABCDEF"}},
		},
	} {
		block.Type, block.Table = layout.BlockTypeChart, "data"

		d, err := Resolve(
			context.Background(),
			map[string]table.Table{"data": source},
			layout.Layout{
				Rows: []layout.Row{{Blocks: []layout.Block{block}}},
			},
			PageContext{NodeIndex: 1},
		)

		var failure BlockError

		require.Nil(t, d)
		require.ErrorAs(t, err, &failure)
		require.Equal(t, RenderFailed, failure.Code)
		require.Equal(
			t,
			"/nodes/1/properties/layout/rows/0/blocks/0",
			failure.Path,
		)
		require.NotContains(t, err.Error(), "private")
	}
}

func TestResolveChartHierarchyCycle(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{
			{Name: "from", Type: table.String},
			{Name: "to", Type: table.String},
			{Name: "value", Type: table.Integer},
		},
		Rows: [][]any{{"A", "B", 2}, {"B", "A", 3}},
	}

	for _, block := range []layout.Block{
		{Kind: layout.ChartKindTreemap, Label: "to", Parent: "from", Value: "value"},
		{Kind: layout.ChartKindSankey, Source: "from", Target: "to", Value: "value"},
	} {
		block.Type, block.Table = layout.BlockTypeChart, "flow"

		_, err := Resolve(
			t.Context(),
			map[string]table.Table{"flow": source},
			layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{block}}}},
			PageContext{NodeIndex: 2},
		)

		var failure BlockError

		require.ErrorAs(t, err, &failure)
		require.Equal(t, RenderFailed, failure.Code)
		require.Equal(
			t,
			"/nodes/2/properties/layout/rows/0/blocks/0",
			failure.Path,
		)
		require.Contains(t, failure.Message, "цикл")
	}
}

func TestResolveTreemapDepthLimit(t *testing.T) {
	for _, test := range []struct {
		name   string
		kind   layout.ChartKind
		depth  int
		reject bool
	}{
		{"256 уровней Treemap", layout.ChartKindTreemap, 256, false},
		{"257 уровней Treemap", layout.ChartKindTreemap, 257, true},
		{"257 уровней Sankey", layout.ChartKindSankey, 257, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := table.Table{
				Columns: []table.Column{
					{Name: "from", Type: table.Integer},
					{Name: "to", Type: table.Integer},
					{Name: "value", Type: table.Integer},
				},
				Rows: make([][]any, test.depth),
			}

			source.Rows[0] = []any{nil, 0, nil}

			for level := 1; level < test.depth; level++ {
				source.Rows[level] = []any{level - 1, level, 1}
			}

			block := layout.Block{
				Type:   layout.BlockTypeChart,
				Table:  "flow",
				Kind:   test.kind,
				Label:  "to",
				Parent: "from",
				Source: "from",
				Target: "to",
				Value:  "value",
			}
			_, err := Resolve(
				t.Context(),
				map[string]table.Table{"flow": source},
				layout.Layout{
					Rows: []layout.Row{{Blocks: []layout.Block{block}}},
				},
				PageContext{NodeIndex: 2},
			)

			if !test.reject {
				require.NoError(t, err)

				return
			}

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, ChartTooLarge, failure.Code)
			require.Equal(
				t,
				"/nodes/2/properties/layout/rows/0/blocks/0",
				failure.Path,
			)
			require.Contains(t, failure.Message, "256")
		})
	}
}
