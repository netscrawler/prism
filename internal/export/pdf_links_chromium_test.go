//go:build chromium

package export

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
)

func TestPDFLinksUseResolvedSourceRows(t *testing.T) {
	t.Parallel()

	const base = "https://docs.example.test/"

	in := rasterChartInput()
	for _, tab := range in.Layout.Tabs {
		for _, row := range tab.Rows {
			for i := range row.Blocks {
				block := &row.Blocks[i]
				if block.Type == layout.BlockTypeChart {
					field := "region"
					if block.Table == "Totals" {
						field = "value"
					}

					block.OnClick = &layout.OnClick{
						Action: "url",
						URL:    base + block.ID + "/${row." + field + "}",
					}
				}
			}
		}
	}

	in.Layout.Tabs[1].Rows = append(in.Layout.Tabs[1].Rows, layout.Row{Blocks: []layout.Block{
		{
			ID: "table", Type: layout.BlockTypeTable, Table: "Sales", Width: 6,
			OnClick: &layout.OnClick{Action: "url", URL: base + "table/${row.region}"},
		},
		{
			ID: "bar", Type: layout.BlockTypeChart, Table: "Sales", Width: 6,
			ChartOptions: layout.ChartOptions{
				Kind: layout.ChartKindBar, SplitBy: "country", X: "region", Value: "value",
			},
			OnClick: &layout.OnClick{Action: "url", URL: base + "bar/${row.region}"},
		},
	}})

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	in.Browser = pool

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	for _, formats := range [][]layout.Format{
		{layout.FormatPDF},
		{layout.FormatPDF, layout.FormatHTML},
	} {
		in.Formats = formats
		got := Render(ctx, in)
		require.Empty(t, got.Errors)
		require.Len(t, got.Artifacts, len(formats))

		pdf := string(got.Artifacts[0].Bytes)
		for _, path := range []string{
			"table/West", "bar/West", "funnel/West", "treemap/West",
			"heatmap/West", "gauge/70,00", "sankey/West",
		} {
			require.True(t, strings.Contains(pdf, "/URI ("+base+path+")"), "не найдена аннотация %s", path)
		}

		if len(formats) == 2 {
			require.NotContains(t, string(got.Artifacts[1].Bytes), base)
			require.NotEmpty(t, got.Artifacts[1].HTML.ClickMap["table"])
		}
	}
}
