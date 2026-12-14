//go:build chromium

package export

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"support_bot/assets"
	"support_bot/internal/export/browser"
	"support_bot/internal/export/layout"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

const (
	kitchenGrid  = 48
	kitchenScale = 2
)

type kitchenRect struct {
	X, Y, Width, Height float64
}

type kitchenGeometry struct {
	Page     int
	Clip     kitchenRect
	PageClip kitchenRect
	RowWidth float64
	Left     float64
	Columns  []float64
}

func TestKitchenXLSXMatchesHTMLAndPNG(t *testing.T) {
	t.Parallel()

	input := kitchenInput(t)

	input.Formats = []layout.Format{
		layout.FormatHTML,
		layout.FormatPNG,
		layout.FormatXLSX,
	}

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	input.Browser = pool

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	output := Render(ctx, input)
	require.Empty(t, output.Errors)
	require.Greater(t, len(output.Artifacts), 2)
	require.Equal(t, layout.FormatHTML, output.Artifacts[0].Format)

	workbook := output.Artifacts[len(output.Artifacts)-1]
	require.Equal(t, layout.FormatXLSX, workbook.Format)

	pages := make([]image.Image, 0, len(output.Artifacts)-2)

	for _, artifact := range output.Artifacts[1 : len(output.Artifacts)-1] {
		require.Equal(t, layout.FormatPNG, artifact.Format)

		page, decodeErr := png.Decode(bytes.NewReader(artifact.Bytes))
		require.NoError(t, decodeErr)

		pages = append(pages, page)
	}

	markup := output.Artifacts[0].Bytes
	dom, err := html.Parse(bytes.NewReader(markup))
	require.NoError(t, err)

	geometry := measureKitchenHTML(ctx, t, pool, markup)

	book, err := excelize.OpenReader(bytes.NewReader(workbook.Bytes))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, book.Close()) })

	tabs := kitchenNodes(dom, kitchenClass("report-panel"))
	sheets := book.GetSheetList()

	require.Len(t, tabs, 2)
	require.Greater(t, len(sheets), len(tabs))

	for i, tab := range tabs {
		labelID := kitchenAttr(tab, "aria-labelledby")
		labels := kitchenNodes(
			dom,
			func(n *html.Node) bool { return kitchenAttr(n, "id") == labelID },
		)
		require.Len(t, labels, 1)
		require.Equal(t, kitchenText(labels[0]), sheets[i])

		t.Run(sheets[i], func(t *testing.T) {
			t.Parallel()

			checkKitchenSheet(t, book, sheets[i], tab, geometry, pages)
		})
	}
}

func measureKitchenHTML(
	ctx context.Context,
	t *testing.T,
	pool *browser.Pool,
	markup []byte,
) map[string]kitchenGeometry {
	t.Helper()

	var pageLayout struct {
		Clips []kitchenRect
		Error any
	}

	var geometry map[string]kitchenGeometry

	err := pool.RunHTML(ctx, markup,
		emulation.SetDeviceMetricsOverride(1123, 1123, kitchenScale, false),
		chromedp.Evaluate(assets.Paginate, &pageLayout,
			func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
				return p.WithAwaitPromise(true)
			}),
		chromedp.Evaluate(`(() => {
			const results = {};
			[...document.querySelectorAll('article.page')].forEach((page, index) => {
				for (const block of page.querySelectorAll('[data-block-id]')) {
					const id = block.dataset.blockId;
					if (Object.hasOwn(results, id)) continue; // продолжение таблицы
					const row = block.parentElement.getBoundingClientRect();
					const rect = block.getBoundingClientRect();
					results[id] = {
						page: index, clip: rect.toJSON(), pageClip: page.getBoundingClientRect().toJSON(),
						rowWidth: row.width, left: rect.x - row.x,
						columns: [...block.querySelectorAll('col')].map(col => col.getBoundingClientRect().width)
					};
				}
			});
			return results;
		})()`, &geometry),
	)
	require.NoError(t, err)
	require.Nil(t, pageLayout.Error)
	require.NotEmpty(t, pageLayout.Clips)

	return geometry
}

type kitchenSheet struct {
	book     *excelize.File
	name     string
	widths   []float64
	merges   map[image.Point]int
	drawings map[image.Point]kitchenDrawing
}

func checkKitchenSheet(
	t *testing.T,
	book *excelize.File,
	name string,
	tab *html.Node,
	geometry map[string]kitchenGeometry,
	pages []image.Image,
) {
	t.Helper()

	sheet := kitchenSheet{
		book: book, name: name,
		widths:   make([]float64, kitchenGrid+1),
		merges:   make(map[image.Point]int),
		drawings: kitchenDrawings(t, book, name),
	}

	for col := 1; col <= kitchenGrid; col++ {
		column, err := excelize.ColumnNumberToName(col)
		require.NoError(t, err)

		width, err := book.GetColWidth(name, column)
		require.NoError(t, err)

		sheet.widths[col] = sheet.widths[col-1] + width
	}

	merges, err := book.GetMergeCells(name)
	require.NoError(t, err)

	for _, merge := range merges {
		startCol, startRow, startErr := excelize.CellNameToCoordinates(
			merge.GetStartAxis(),
		)
		endCol, endRow, endErr := excelize.CellNameToCoordinates(
			merge.GetEndAxis(),
		)

		require.NoError(t, startErr)
		require.NoError(t, endErr)
		require.Equal(t, startRow, endRow)
		require.LessOrEqual(t, endCol, kitchenGrid)

		sheet.merges[image.Pt(startCol, startRow)] = endCol - startCol + 1
	}

	rows, err := book.GetRows(name)
	require.NoError(t, err)

	for row, cells := range rows {
		for column, value := range cells {
			if value != "" {
				require.Contains(
					t,
					sheet.merges,
					image.Pt(column+1, row+1),
					"unmerged content at column %d row %d",
					column+1,
					row+1,
				)
			}
		}
	}

	var previousEnd int

	for _, row := range kitchenNodes(tab, kitchenClass("report-row")) {
		rowNumber := sheet.nextRow(t)
		require.Greater(t, rowNumber, previousEnd)

		for _, block := range kitchenNodes(row, func(n *html.Node) bool { return kitchenAttr(n, "data-block-id") != "" }) {
			id := kitchenAttr(block, "data-block-id")
			blockGeometry, ok := geometry[id]
			require.True(t, ok, id)

			t.Run(id, func(t *testing.T) {
				left := sheet.nextColumn(t, rowNumber)
				drawing, chart := sheet.drawings[image.Pt(left, rowNumber)]

				options := kitchenNodes(block, kitchenClass("report-chart"))
				if len(options) != 0 {
					require.True(
						t,
						chart,
						"drawing at row %d, col %d",
						rowNumber,
						left,
					)
					delete(sheet.drawings, image.Pt(left, rowNumber))

					title := kitchenNodes(block, kitchenClass("blk-title"))
					require.Len(t, title, 1)
					checkKitchenChart(
						t,
						sheet,
						blockGeometry,
						options[0],
						kitchenText(title[0]),
						drawing,
						pages,
					)

					previousEnd = max(previousEnd, drawing.To.Row)

					return
				}

				require.False(t, chart)

				point := image.Pt(left, rowNumber)
				width := sheet.merges[point]
				require.Positive(
					t,
					width,
					"merge at row %d, column %d",
					rowNumber,
					left,
				)
				sheet.checkSpan(
					t,
					blockGeometry.Left/blockGeometry.RowWidth,
					0,
					float64(left-1),
				)
				sheet.checkSpan(
					t,
					blockGeometry.Clip.Width/blockGeometry.RowWidth,
					float64(left-1),
					float64(left+width-1),
				)

				end := sheet.checkBlock(t, block, blockGeometry, point, width)

				previousEnd = max(previousEnd, end)
			})
		}
	}

	require.Empty(t, sheet.merges, "unexpected Excel cells")
	require.Empty(t, sheet.drawings, "unexpected Excel drawings")
}

func (s kitchenSheet) nextRow(t *testing.T) int {
	t.Helper()

	row := excelize.TotalRows
	for point := range s.merges {
		row = min(row, point.Y)
	}

	for point := range s.drawings {
		row = min(row, point.Y)
	}

	require.Less(t, row, excelize.TotalRows, "missing Excel report row")

	return row
}

func (s kitchenSheet) nextColumn(t *testing.T, row int) int {
	t.Helper()

	column := kitchenGrid + 1
	for point := range s.merges {
		if point.Y == row {
			column = min(column, point.X)
		}
	}

	for point := range s.drawings {
		if point.Y == row {
			column = min(column, point.X)
		}
	}

	require.LessOrEqual(
		t,
		column,
		kitchenGrid,
		"missing Excel block in row %d",
		row,
	)

	return column
}

// Excel border coordinates count columns from zero and can fall inside a drawing's last column.
func (s kitchenSheet) checkSpan(t *testing.T, fraction, first, last float64) {
	t.Helper()

	require.GreaterOrEqual(t, first, 0.0)
	require.GreaterOrEqual(t, last, first)
	require.LessOrEqual(t, last, float64(kitchenGrid))

	widthAt := func(column float64) float64 {
		index := int(column)
		width := s.widths[index]

		if index < kitchenGrid {
			width += (column - float64(index)) * (s.widths[index+1] - width)
		}

		return width
	}

	assert.InDelta(
		t,
		fraction,
		(widthAt(last)-widthAt(first))/s.widths[kitchenGrid],
		1.0/kitchenGrid,
		"Excel columns %.2f..%.2f vs HTML span %.2f%%",
		first,
		last,
		fraction*100,
	)
}

func (s kitchenSheet) checkBlock(
	t *testing.T,
	block *html.Node,
	geometry kitchenGeometry,
	start image.Point,
	width int,
) int {
	t.Helper()

	current := start
	for _, n := range kitchenNodes(block, func(n *html.Node) bool {
		for _, class := range []string{
			"blk-title", "report-heading", "metric-label", "metric-value", "metric-delta", "report-text", "report-divider",
		} {
			if kitchenClass(class)(n) {
				return true
			}
		}

		return false
	}) {
		require.Equal(t, width, s.readCell(t, n, current))

		current.Y++
	}

	for _, row := range kitchenNodes(block, func(n *html.Node) bool { return n.Data == "tr" }) {
		cells := kitchenNodes(
			row,
			func(n *html.Node) bool { return n.Data == "td" || n.Data == "th" },
		)
		require.NotEmpty(t, cells)

		col := current.X
		for i, cell := range cells {
			next := col + s.readCell(t, cell, image.Pt(col, current.Y))
			if row.Parent.Data == "thead" {
				require.Len(t, geometry.Columns, len(cells))

				fraction := geometry.Columns[i] / sumKitchenWidths(
					geometry.Columns,
				)
				s.checkSpan(
					t,
					fraction*geometry.Clip.Width/geometry.RowWidth,
					float64(col-1),
					float64(next-1),
				)
			}

			col = next
		}

		assert.Equal(t, start.X+width, col, "table row %d", current.Y)

		current.Y++
	}

	for _, note := range kitchenNodes(block, kitchenClass("table-limit")) {
		require.Equal(t, width, s.readCell(t, note, current))

		current.Y++
	}

	require.Greater(t, current.Y, start.Y, "unhandled HTML block")

	return current.Y - 1
}

func sumKitchenWidths(widths []float64) float64 {
	var sum float64

	for _, width := range widths {
		sum += width
	}

	return sum
}

func (s kitchenSheet) readCell(
	t *testing.T,
	n *html.Node,
	point image.Point,
) int {
	t.Helper()

	cell, err := excelize.CoordinatesToCellName(point.X, point.Y)
	require.NoError(t, err)

	width := s.merges[point]
	require.Positive(t, width, "missing merged Excel cell %s", cell)
	delete(s.merges, point)

	text, err := s.book.GetCellValue(s.name, cell)
	require.NoError(t, err)

	kind, kindErr := s.book.GetCellType(s.name, cell)
	require.NoError(t, kindErr)

	// An empty type attribute also represents an OOXML number.
	if kind == excelize.CellTypeUnset {
		raw, rawErr := s.book.GetCellValue(
			s.name,
			cell,
			excelize.Options{RawCellValue: true},
		)
		require.NoError(t, rawErr)

		if _, parseErr := strconv.ParseFloat(raw, 64); parseErr == nil {
			kind = excelize.CellTypeNumber
		}
	}

	if kind == excelize.CellTypeNumber {
		// Excelize formats numbers with US separators. Use the same locale as HTML (E04).
		text = strings.NewReplacer(",", "\u00a0", ".", ",").Replace(text)
	}

	assert.Equal(t, kitchenText(n), text, "cell %s", cell)

	style := kitchenAttr(n, "style")
	if n.Data == "hr" || strings.Contains(style, "background-color:") {
		id, styleErr := s.book.GetCellStyle(s.name, cell)
		require.NoError(t, styleErr)

		excelStyle, styleErr := s.book.GetStyle(id)
		require.NoError(t, styleErr)

		if n.Data == "hr" {
			require.NotEmpty(t, excelStyle.Border, "divider in %s", cell)
		}

		for declaration := range strings.SplitSeq(style, ";") {
			key, value, _ := strings.Cut(declaration, ":")
			if strings.TrimSpace(key) == "background-color" {
				require.Equal(t, "pattern", excelStyle.Fill.Type, cell)
				assert.Equal(
					t,
					[]string{
						strings.ToUpper(
							strings.TrimPrefix(strings.TrimSpace(value), "#"),
						),
					},
					excelStyle.Fill.Color,
					"cell %s",
					cell,
				)
			}
		}
	}

	return width
}

func kitchenNodes(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var nodes []*html.Node

	for n := range root.Descendants() {
		if n.Type == html.ElementNode && match(n) {
			nodes = append(nodes, n)
		}
	}

	return nodes
}

func kitchenClass(class string) func(*html.Node) bool {
	return func(n *html.Node) bool {
		return slices.Contains(strings.Fields(kitchenAttr(n, "class")), class)
	}
}

func kitchenAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}

	return ""
}

func kitchenText(root *html.Node) string {
	var text strings.Builder

	for n := range root.Descendants() {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
		}
	}

	return strings.TrimSpace(text.String())
}

func kitchenPart(t *testing.T, book *excelize.File, name string) []byte {
	t.Helper()

	part, ok := book.Pkg.Load(name)
	require.True(t, ok, "missing workbook part %s", name)

	data, ok := part.([]byte)
	require.True(t, ok, name)

	return data
}
