package export

import (
	"context"
	"errors"
	"testing"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestRenderRasterChartsWithoutChromium(t *testing.T) {
	t.Parallel()

	in := rasterChartInput()

	in.Formats = []layout.Format{layout.FormatHTML, layout.FormatXLSX}
	in.Layout.Rows, in.Layout.Tabs = in.Layout.Tabs[0].Rows, nil

	out := Render(t.Context(), in)
	require.Len(t, out.Artifacts, 1)
	require.Equal(t, layout.FormatHTML, out.Artifacts[0].Format)
	require.Contains(
		t,
		string(out.Artifacts[0].Bytes),
		`data-block-id="funnel"`,
	)

	var failure document.BlockError

	require.Len(t, out.Errors, 1)
	require.ErrorAs(t, out.Errors[layout.FormatXLSX], &failure)
	require.Equal(t, document.RenderFailed, failure.Code)
	require.Equal(t, "/nodes/3/properties/layout/rows/0/blocks/0", failure.Path)
}

func TestRenderRasterChartCaptureErrorPath(t *testing.T) {
	t.Parallel()

	in := rasterChartInput()

	in.Formats = []layout.Format{layout.FormatPDF, layout.FormatXLSX}

	printed := 0
	out := render(t.Context(), in, func(
		_ context.Context, markup []byte, pdf, png bool, ids []string, _ map[string][]string,
	) (browser.Result, error) {
		printed++

		require.NotEmpty(t, markup)
		require.True(t, pdf)
		require.False(t, png)
		require.Equal(
			t,
			[]string{"funnel", "treemap", "heatmap", "gauge", "sankey"},
			ids,
		)

		return browser.Result{
			PDF: []byte("%PDF"),
			ChartError: &browser.ChartCaptureError{
				Block: "sankey",
				Err:   errors.New("private browser diagnostic"),
			},
		}, nil
	})
	require.Equal(t, 1, printed)
	require.Len(t, out.Artifacts, 1)
	require.Equal(t, layout.FormatPDF, out.Artifacts[0].Format)

	var failure document.BlockError

	require.Len(t, out.Errors, 1)
	require.ErrorAs(t, out.Errors[layout.FormatXLSX], &failure)
	require.Equal(t, document.RenderFailed, failure.Code)
	require.Equal(
		t,
		"/nodes/3/properties/layout/tabs/1/rows/0/blocks/1",
		failure.Path,
	)
	require.NotContains(t, failure.Message, "private browser diagnostic")
}

func TestRenderNativeChartXLSXWithoutChromium(t *testing.T) {
	t.Parallel()

	in := rasterChartInput()

	in.Formats = []layout.Format{layout.FormatXLSX}
	in.Layout = layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
		{
			ID:     "native",
			Type:   layout.BlockTypeChart,
			Width:  12,
			Table:  "Sales",
			Kind:   layout.ChartKindLine,
			X:      "region",
			Series: []layout.Series{{Field: "value"}},
		},
	}}}}

	out := Render(t.Context(), in)
	require.Empty(t, out.Errors)
	require.Len(t, out.Artifacts, 1)
	require.Equal(t, layout.FormatXLSX, out.Artifacts[0].Format)
	require.NotEmpty(t, out.Artifacts[0].Bytes)
}

func rasterChartInput() Input {
	chart := func(options layout.ChartOptions, source string) layout.Block {
		options.Height = "s"

		block := layout.Block{
			ID:           string(options.Kind),
			Type:         layout.BlockTypeChart,
			Width:        6,
			Title:        string(options.Kind),
			Table:        source,
			ChartOptions: options,
		}
		if options.Kind == layout.ChartKindFunnel ||
			options.Kind == layout.ChartKindTreemap {
			block.Label = "region"
		}

		return block
	}

	return Input{
		PageContext: document.PageContext{NodeIndex: 3},
		Layout: layout.Layout{Tabs: []layout.Tab{
			{ID: "summary", Title: "Сводка", Rows: []layout.Row{
				{Blocks: []layout.Block{
					chart(
						layout.ChartOptions{
							Kind:  layout.ChartKindFunnel,
							Value: "value",
						},
						"Sales",
					),
					chart(
						layout.ChartOptions{
							Kind:   layout.ChartKindTreemap,
							Value:  "value",
							Parent: "country",
						},
						"Sales",
					),
				}},
				{Blocks: []layout.Block{
					chart(
						layout.ChartOptions{
							Kind:  layout.ChartKindHeatmap,
							X:     "country",
							Y:     "region",
							Value: "value",
						},
						"Sales",
					),
					chart(layout.ChartOptions{
						Kind:  layout.ChartKindGauge,
						Value: "value",
						Min:   new(0.0),
						Max:   new(100.0),
						Thresholds: []layout.Threshold{
							{To: 100, Color: "blue"},
						},
					}, "Totals"),
				}},
			}},
			{
				ID:    "details",
				Title: "Потоки",
				Rows: []layout.Row{{Blocks: []layout.Block{
					{
						ID:    "intro",
						Type:  layout.BlockTypeHeading,
						Width: 6,
						Text:  "Потоки",
					},
					chart(layout.ChartOptions{
						Kind:   layout.ChartKindSankey,
						Source: "country",
						Target: "region",
						Value:  "value",
					}, "Sales"),
				}}},
			},
		}},
		Tables: map[string]table.Table{
			"Sales": {
				Columns: []table.Column{
					{Name: "country", Type: table.String},
					{Name: "region", Type: table.String},
					{Name: "value", Type: table.Number},
				},
				Rows: [][]any{
					{"A", "North", 40.0},
					{"A", "South", 20.0},
					{"B", "West", 10.0},
				},
			},
			"Totals": {
				Columns: []table.Column{{Name: "value", Type: table.Number}},
				Rows:    [][]any{{70.0}},
			},
		},
	}
}
