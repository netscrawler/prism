package html

import (
	"bytes"
	"strings"
	"testing"

	"prism/internal/export/document"
	"prism/internal/export/layout"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestExternalLinkHints(t *testing.T) {
	doc := resolveCharts(t, "line", "area")
	link := &document.ClickBlock{
		Action: layout.OnClick{Action: "url"},
		Rows:   []map[string]any{{"url": "https://example.test/private"}},
	}

	doc.Tabs[0].Rows[0].Blocks[0].Click = link

	table := resolveSales(t).Tabs[1].Rows[0].Blocks[0]

	table.Click = link
	table.Table.Clickable = true
	doc.Tabs[0].Rows = append(
		doc.Tabs[0].Rows,
		document.Row{Blocks: []document.Block{table}},
	)

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	for _, id := range []string{"line", "regional-revenue"} {
		block := elementWithAttr(t, root, "data-block-id", id)
		require.Contains(t, nodeText(block), "в новой вкладке")
	}

	require.NotContains(
		t,
		nodeText(elementWithAttr(t, root, "data-block-id", "area")),
		"в новой вкладке",
	)
	require.False(
		t,
		bytes.Contains(result.HTML, []byte("example.test/private")),
	)
}

func TestRenderTableCells(t *testing.T) {
	doc := resolveSales(t)
	view := doc.Tabs[1].Rows[0].Blocks[0].Table

	view.Columns[0].Width = 2
	view.Columns[1].Width = 1
	view.Columns[1].Align = "right"

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	block := elementWithAttr(t, root, "data-block-id", "regional-revenue")
	dataRows := elementsWithAttr(block, "class", "table-row")
	require.Len(t, dataRows, view.Shown)

	for rowIndex, row := range dataRows {
		cells := rowCells(row)
		require.Len(t, cells, len(view.Columns))

		for columnIndex, cell := range cells {
			require.Equal(
				t,
				view.Columns[columnIndex].Title,
				attr(cell, "data-field"),
			)
			require.Equal(
				t,
				view.Cells[rowIndex][columnIndex].Text,
				nodeText(cell),
			)
		}
	}

	groupRows := elementsWithAttr(block, "class", "table-group")
	totalRows := elementsWithAttr(block, "class", "table-totals")

	require.Len(t, groupRows, len(view.Groups))
	require.Len(t, totalRows, len(view.Groups)+1)

	for i, group := range view.Groups {
		require.Equal(t, group.Title, strings.TrimSpace(nodeText(groupRows[i])))
		require.Equal(
			t,
			group.Totals["revenue"].Text,
			nodeText(rowCells(totalRows[i])[1]),
		)
	}

	total := totalRows[len(totalRows)-1]
	require.Equal(t, view.Totals["revenue"].Text, nodeText(rowCells(total)[1]))
	require.Equal(t, "tfoot", total.Parent.Data)
	require.Equal(
		t,
		view.LimitNote,
		nodeText(elementWithAttr(t, block, "class", "table-limit")),
	)

	firstValue := rowCells(dataRows[0])[1]
	style := view.Cells[0][1].Style

	require.Equal(t, "align-right cell-bold", attr(firstValue, "class"))
	require.Contains(
		t,
		attr(firstValue, "style"),
		"background-color: "+style.BG,
	)
	require.Contains(t, attr(firstValue, "style"), "color: "+style.FG)

	bar := elementWithAttr(t, firstValue, "class", "mini-bar")
	require.Equal(
		t,
		"width: 50.000000%; background-color: #0C6B64",
		attr(bar, "style"),
	)
	require.Contains(
		t,
		string(result.HTML),
		`<col style="width: 66.666667%"><col style="width: 33.333333%">`,
	)
}

func TestRenderHiddenGroupAndNegativeMiniBar(t *testing.T) {
	doc := resolveSales(t)
	view := doc.Tabs[1].Rows[0].Blocks[0].Table

	view.Groups[1].Cells = nil

	ratio := -0.5

	view.Groups[0].Cells[0][1].Bar = &ratio

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	block := elementWithAttr(t, root, "data-block-id", "regional-revenue")
	require.Len(t, elementsWithAttr(block, "class", "table-group"), 1)
	require.Len(t, elementsWithAttr(block, "class", "table-totals"), 2)

	bar := elementWithAttr(t, block, "class", "mini-bar negative")
	require.Equal(
		t,
		"width: 25.000000%; background-color: #0C6B64",
		attr(bar, "style"),
	)
	require.Contains(
		t,
		string(result.HTML),
		".mini-bar.negative { left: auto; right: 50%; }",
	)
}

func TestRenderSalesBlocks(t *testing.T) {
	doc := resolveSales(t)
	summary := doc.Tabs[0].Rows

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	metric := summary[1].Blocks[0].Metric
	require.Equal(
		t,
		metric.Label,
		nodeText(elementWithAttr(t, root, "class", "metric-label")),
	)
	require.Equal(
		t,
		metric.Value.Text,
		nodeText(elementWithAttr(t, root, "class", "metric-value")),
	)

	delta := elementWithAttr(t, root, "class", "metric-delta")
	require.Equal(
		t,
		metric.Delta.Absolute.Text+" ("+metric.Delta.Relative.Text+")",
		nodeText(delta),
	)
	require.Equal(t, "color: "+metric.Delta.Color, attr(delta, "style"))

	heading := elementWithAttr(t, root, "class", "report-heading")
	require.Equal(t, summary[0].Blocks[0].Heading.Text, nodeText(heading))
	require.Equal(
		t,
		"hr",
		elementWithAttr(t, root, "class", "report-divider").Data,
	)

	chart := elementWithAttr(t, root, "class", "report-chart")
	require.Equal(t, "daily-revenue", attr(chart.Parent, "data-block-id"))
	require.Contains(
		t,
		string(result.HTML),
		"<strong>Всего записей:</strong> 4",
	)
}

func rowCells(row *html.Node) []*html.Node {
	var cells []*html.Node

	for child := range row.ChildNodes() {
		if child.Data == "td" {
			cells = append(cells, child)
		}
	}

	return cells
}

func elementsWithAttr(root *html.Node, key, value string) []*html.Node {
	var nodes []*html.Node

	for node := range root.Descendants() {
		if attr(node, key) == value {
			nodes = append(nodes, node)
		}
	}

	return nodes
}

func elementWithAttr(
	t *testing.T,
	root *html.Node,
	key, value string,
) *html.Node {
	t.Helper()

	nodes := elementsWithAttr(root, key, value)
	require.NotEmpty(t, nodes, "%s=%q", key, value)

	return nodes[0]
}

func nodeText(root *html.Node) string {
	var text strings.Builder

	for node := range root.Descendants() {
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
		}
	}

	return text.String()
}
