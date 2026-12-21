//go:build chromium

package browser

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/render/html"
	"prism/internal/export/table"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestRenderPaginatedReport(t *testing.T) {
	t.Parallel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	const rowCount = 40

	rows := make([][]any, rowCount)

	for i := range rows {
		rows[i] = []any{strconv.Itoa(i), i}
	}

	tableOptions := layout.TableOptions{
		Columns: []layout.Column{{Field: "Номер"}},
	}
	chartOptions := layout.ChartOptions{
		Kind: "line", X: "Номер", Series: []layout.Series{{Field: "y"}},
	}

	input := layout.Layout{
		Page: layout.Page{
			Orientation: "portrait",
			Header:      "Отчёт ${report.title}",
			Footer:      "Стр. для ${report.title}",
		},
		Tabs: []layout.Tab{
			{
				ID:    "items",
				Title: "Позиции",
				Rows: []layout.Row{{Blocks: []layout.Block{
					{
						ID:    "lead",
						Type:  layout.BlockTypeHeading,
						Width: 4,
						Text:  "Рядом с таблицей",
					},
					{
						ID:           "items",
						HeightPX:     480,
						Type:         layout.BlockTypeTable,
						Width:        8,
						Table:        "items",
						TableOptions: tableOptions,
					},
				}}},
			},
			{
				ID:    "notes",
				Title: "Обзор",
				Rows: []layout.Row{
					{Blocks: []layout.Block{
						{
							ID:    "notes",
							Type:  layout.BlockTypeHeading,
							Width: 12,
							Text:  "Примечания",
						},
					}},
					{Blocks: []layout.Block{
						{
							ID:           "trend",
							HeightPX:     350,
							Type:         layout.BlockTypeChart,
							Width:        12,
							Table:        "items",
							ChartOptions: chartOptions,
						},
					}},
				},
			},
		},
	}
	data := map[string]table.Table{"items": {
		Columns: []table.Column{
			{Name: "Номер", Type: table.String},
			{Name: "y", Type: table.Integer},
		},
		Rows: rows,
	}}
	markup := renderTestHTML(ctx, t, input, data)
	result, err := pool.RenderWithCharts(
		ctx,
		markup,
		true,
		true,
		[]string{"trend"},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, result.PDFError)
	require.NoError(t, result.PNGError)
	require.NoError(t, result.ChartError)
	require.Len(t, result.ChartImages, 1)
	assertChartSize(t, result.ChartImages["trend"], 178/25.4*96*2, 384*2)
	require.Len(t, result.PNG, 3)
	require.Len(
		t,
		regexp.MustCompile(`/Type\s*/Page\b`).FindAll(result.PDF, -1),
		len(result.PNG),
	)

	for _, shot := range result.PNG {
		image, decodeErr := png.DecodeConfig(bytes.NewReader(shot))
		require.NoError(t, decodeErr)
		require.InDelta(t, 210/25.4*96*2, image.Width, 2)
		require.InDelta(t, 297/25.4*96*2, image.Height, 2)
	}

	var pages []struct {
		Tab      string   `json:"tab"`
		TabTitle string   `json:"tabTitle"`
		Header   string   `json:"header"`
		Footer   string   `json:"footer"`
		Heading  string   `json:"heading"`
		Rows     []string `json:"rows"`
		Thead    string   `json:"thead"`
		Minimum  string   `json:"minimum"`
		TableAbs float64  `json:"tableAbs"`
		Chart    bool     `json:"chart"`
	}

	err = pool.RunHTML(ctx, markup, paginate(&pagination{}), chromedp.Evaluate(`
		Array.from(document.querySelectorAll('.page'), page => {
			const table = page.querySelector('[data-block-id=items]');
			return {
				tab: page.dataset.tabId,
				tabTitle: page.querySelector('.page-tab-title')?.textContent,
				header: page.querySelector('.report-header').textContent,
				footer: page.querySelector('.report-footer').textContent,
				heading: page.querySelector('.report-heading')?.textContent,
				rows: Array.from(page.querySelectorAll('.table-row'), row => row.textContent.trim()),
				thead: page.querySelector('thead')?.textContent.trim(),
				minimum: table?.style.minHeight,
				tableAbs: table && table.getBoundingClientRect().left - page.getBoundingClientRect().left,
				chart: Boolean(page.querySelector('[data-chart-canvas] svg')),
			};
		})`, &pages))
	require.NoError(t, err)
	require.Len(t, pages, 3)

	for _, page := range pages {
		require.Equal(t, "Отчёт Заказы", page.Header)
		require.Equal(t, "Стр. для Заказы", page.Footer)
	}

	require.Equal(t, "Рядом с таблицей", pages[0].Heading)
	require.Empty(t, pages[1].Heading)
	require.Equal(t, "480px", pages[0].Minimum)
	require.Empty(t, pages[1].Minimum)
	require.Equal(t, "Примечания", pages[2].Heading)
	require.Equal(t, "Позиции", pages[0].TabTitle)
	require.Empty(t, pages[1].TabTitle)
	require.Equal(t, "Обзор", pages[2].TabTitle)
	require.True(t, pages[2].Chart)
	require.InDelta(t, pages[0].TableAbs, pages[1].TableAbs, 0.1)

	for _, page := range pages[:2] {
		require.Equal(t, "items", page.Tab)
		require.Equal(t, "Номер", page.Thead)
		require.NotEmpty(t, page.Rows)
	}

	require.Equal(t, "notes", pages[2].Tab)
	require.Empty(t, pages[2].Rows)

	expected := make([]string, 0, rowCount)

	for i := range rowCount {
		expected = append(expected, strconv.Itoa(i))
	}

	require.Equal(t, expected, append(pages[0].Rows, pages[1].Rows...))
}

func TestRenderReportsOversizedBlock(t *testing.T) {
	t.Parallel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	input := layout.Layout{
		Page: layout.Page{Orientation: "landscape"},
		Rows: []layout.Row{
			{Blocks: []layout.Block{{
				ID:    "oversized",
				Type:  layout.BlockTypeText,
				Width: 12,
				Text:  strings.Repeat("Подробности отчёта\n\n", 80),
			}}},
			{Blocks: []layout.Block{testChart("funnel")}},
		},
	}
	result, err := pool.RenderWithCharts(
		ctx,
		renderTestHTML(ctx, t, input, testChartTables()),
		true,
		true,
		[]string{"funnel"},
		nil,
	)

	var failure *PaginationError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "block_too_tall", failure.Code)
	require.Equal(t, "/rows/0/blocks/0", failure.Path)
	require.Equal(t, "oversized", failure.Block)
	require.Empty(t, result.PDF)
	require.Empty(t, result.PNG)
	require.NoError(t, result.ChartError)
	require.Len(t, result.ChartImages, 1)
	assertChartSize(t, result.ChartImages["funnel"], 265/25.4*96*2, 354*2)
}

func TestRenderChartsOnRibbon(t *testing.T) {
	t.Parallel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	const id = `funnel'["]#`

	input := layout.Layout{Tabs: []layout.Tab{
		{
			ID:    "first",
			Title: "Сводка",
			Rows: []layout.Row{{Blocks: []layout.Block{
				{
					ID:    "intro",
					Type:  layout.BlockTypeHeading,
					Width: 12,
					Text:  "Сводка",
				},
			}}},
		},
		{
			ID:    "second",
			Title: "Воронка",
			Rows:  []layout.Row{{Blocks: []layout.Block{testChart(id)}}},
		},
	}}
	markup := renderTestHTML(ctx, t, input, testChartTables())
	result, err := pool.RenderWithCharts(
		ctx,
		markup,
		false,
		false,
		[]string{id},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, result.ChartError)
	require.Empty(t, result.PDF)
	require.Empty(t, result.PNG)
	require.Len(t, result.ChartImages, 1)
	assertChartSize(t, result.ChartImages[id], 178/25.4*96*2, 354*2)

	result, err = pool.RenderWithCharts(
		ctx,
		markup,
		true,
		true,
		[]string{id, "missing"},
		nil,
	)
	require.NoError(t, err)
	require.NoError(t, result.PDFError)
	require.NoError(t, result.PNGError)
	require.NotEmpty(t, result.PDF)
	require.Len(t, result.PNG, 2)

	var failure *ChartCaptureError

	require.ErrorAs(t, result.ChartError, &failure)
	require.Equal(t, "missing", failure.Block)
	require.ErrorContains(t, failure.Unwrap(), "block is not rendered")
	require.Nil(t, result.ChartImages)
}

func testChart(id string) layout.Block {
	options := layout.ChartOptions{Kind: layout.ChartKindFunnel, Value: "value"}

	return layout.Block{
		ID:           id,
		Type:         layout.BlockTypeChart,
		Width:        12,
		Table:        "funnel",
		Label:        "label",
		ChartOptions: options,
	}
}

func testChartTables() map[string]table.Table {
	return map[string]table.Table{"funnel": {
		Columns: []table.Column{
			{Name: "label", Type: table.String},
			{Name: "value", Type: table.Integer},
		},
		Rows: [][]any{{"Визиты", 10}, {"Заявки", 5}, {"Успешные", 2}},
	}}
}

func assertChartSize(t *testing.T, data []byte, width, height float64) {
	t.Helper()

	picture, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)

	bounds := picture.Bounds()
	require.InDelta(t, width, bounds.Dx(), 2)
	require.InDelta(t, height, bounds.Dy(), 2)

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := picture.At(x, y).RGBA()
			// Первый цвет палитры подтверждает, что сам график попал в снимок.
			if r == 0x1d1d && g == 0x4e4e && b == 0xd8d8 {
				return
			}
		}
	}

	t.Fatal("chart image does not contain its series color")
}

func renderTestHTML(
	ctx context.Context,
	t *testing.T,
	input layout.Layout,
	data map[string]table.Table,
) []byte {
	t.Helper()

	doc, err := document.Resolve(
		ctx,
		data,
		input,
		document.PageContext{Title: "Заказы"},
	)
	require.NoError(t, err)

	rendered, err := html.Render(doc)
	require.NoError(t, err)

	return rendered.HTML
}
