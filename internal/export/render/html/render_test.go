package html

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestRenderSalesLayout(t *testing.T) {
	result, err := Render(resolveSales(t))
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)
	require.Equal(t, `html ru
title Продажи за три дня
main report-page
header Продажи за три дня
radio report-tab-0 report-panel-0 checked
label report-tab-0 Сводка
panel report-panel-0 report-label-0 summary
row
block heading grid-column: span 12
row
block total-revenue grid-column: span 4
block daily-revenue grid-column: span 8
row
block separator grid-column: span 12
row
block description grid-column: span 12
radio report-tab-1 report-panel-1
label report-tab-1 Регионы
panel report-panel-1 report-label-1 regions
row
block regional-revenue grid-column: span 12
table-mode
checkbox
footer Дней в отчёте: 3`, reportStructure(root))

	markup := string(result.HTML)
	require.Contains(t, markup, "width: 210mm")
	require.Contains(t, markup, `id="prism-window"`)
	require.Contains(t, markup, "@media screen")
	require.Contains(
		t,
		markup,
		"#prism-window:target ~ .report-page .report-text",
	)
	require.Contains(t, markup, "Arial, \"Liberation Sans\", sans-serif")
	require.Contains(
		t,
		markup,
		"grid-template-columns: repeat(12, minmax(0, 1fr))",
	)
	require.Contains(t, markup, "input:checked ~ .report-panel")
	require.Contains(t, markup, "input:focus-visible + label")
}

func TestRenderUntabbedLandscape(t *testing.T) {
	doc := document.Doc{
		Page: layout.Page{Orientation: "landscape", Title: "Отчёт"},
		Tabs: []document.Tab{{Rows: []document.Row{{Blocks: []document.Block{
			{ID: "summary", Width: 12},
		}}}}},
	}

	result, err := Render(&doc)
	require.NoError(t, err)

	markup := string(result.HTML)
	require.Contains(t, markup, "report-page landscape")
	require.Contains(t, markup, ".report-page.landscape { width: 297mm; }")
	require.Contains(t, markup, `data-block-id="summary"`)
	require.NotContains(t, markup, `type="radio"`)
}

func resolveSales(t *testing.T) *document.Doc {
	t.Helper()

	properties, err := os.ReadFile("../../testdata/fixtures/sales-report.json")
	require.NoError(t, err)

	input, err := os.ReadFile("../../testdata/fixtures/sales-tables.json")
	require.NoError(t, err)

	var (
		report layout.Report
		tables map[string]table.Table
	)

	require.NoError(t, json.Unmarshal(properties, &report))
	require.NoError(t, json.Unmarshal(input, &tables))

	doc, err := document.Resolve(
		t.Context(),
		tables,
		report.Layout,
		document.PageContext{Title: report.Title},
	)
	require.NoError(t, err)

	return doc
}

func reportStructure(root *html.Node) string {
	var lines []string

	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		if line := structuralLine(node); line != "" {
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "\n")
}

func structuralLine(node *html.Node) string {
	switch attr(node, "class") {
	case "report-header", "report-footer":
		return node.Data + " " + node.FirstChild.Data
	case "report-panel":
		return strings.Join([]string{
			"panel",
			attr(node, "id"),
			attr(node, "aria-labelledby"),
			attr(node, "data-tab-id"),
		}, " ")

	case "table-mode":
		return "table-mode"
	case "report-row":
		return "row"
	case "blk":
		return "block " + attr(
			node,
			"data-block-id",
		) + " " + attr(
			node,
			"style",
		)
	}

	switch node.Data {
	case "html":
		return "html " + attr(node, "lang")
	case "title":
		return "title " + node.FirstChild.Data
	case "main":
		return "main " + attr(node, "class")
	case "input":
		if attr(node, "type") == "checkbox" {
			return "checkbox"
		}

		line := attr(node, "type") + " " + attr(node, "id") + " " +
			attr(node, "aria-controls")
		for _, attribute := range node.Attr {
			if attribute.Key == "checked" {
				return line + " checked"
			}
		}

		return line

	case "label":
		return "label " + attr(node, "for") + " " + node.FirstChild.Data
	}

	return ""
}

func attr(node *html.Node, key string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == key {
			return attribute.Val
		}
	}

	return ""
}
