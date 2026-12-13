package html

import (
	"bytes"
	"testing"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestRenderEscapesReportData(t *testing.T) {
	const (
		literal      = `<script>текст</script>"`
		authorURL    = "https://example.test/guide"
		dynamicURL   = "https://example.test/dynamic"
		dynamicText  = "[подпись](" + dynamicURL + ") **выделение**"
		markdownText = "**${params.literal}** ${params.syntax}\n\n" +
			"[${params.literal}](" + authorURL + ")\n\n" +
			"[адрес](${params.url})"
	)

	input := layout.Layout{
		Page: layout.Page{Header: "${params.literal}"},
		Rows: []layout.Row{
			{Blocks: []layout.Block{{
				ID:      "details",
				Type:    layout.BlockTypeTable,
				Width:   12,
				Table:   "messages",
				Columns: []layout.Column{{Field: "text", Title: literal}},
			}}},
			{Blocks: []layout.Block{
				{
					ID:    "heading",
					Type:  layout.BlockTypeHeading,
					Width: 12,
					Text:  literal,
				},
			}},
			{Blocks: []layout.Block{
				{
					ID:    "description",
					Type:  layout.BlockTypeText,
					Width: 12,
					Text:  markdownText,
				},
			}},
		},
	}

	doc, err := document.Resolve(
		t.Context(),
		map[string]table.Table{
			"messages": {
				Columns: []table.Column{{Name: "text", Type: table.String}},
				Rows:    [][]any{{literal}},
			},
		},
		input,
		document.PageContext{Params: map[string]any{
			"literal": literal,
			"syntax":  dynamicText,
			"url":     dynamicURL,
		}},
	)
	require.NoError(t, err)

	result, err := Render(doc)
	require.NoError(t, err)
	require.Empty(t, result.ScriptHashes)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	row := elementWithAttr(t, root, "class", "table-row")
	require.Equal(t, literal, nodeText(rowCells(row)[0]))
	require.Equal(
		t,
		literal,
		nodeText(elementWithAttr(t, root, "scope", "col")),
	)
	require.Equal(
		t,
		literal,
		nodeText(elementWithAttr(t, root, "class", "report-heading")),
	)
	require.Equal(
		t,
		literal,
		nodeText(elementWithAttr(t, root, "class", "report-header")),
	)

	reportText := elementWithAttr(t, root, "class", "report-text")
	require.Contains(t, nodeText(reportText), literal+" "+dynamicText)
	require.Contains(t, nodeText(reportText), "[адрес]("+dynamicURL+")")

	var hrefs, strong []string

	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		require.NotEqual(t, "script", node.Data)

		if node.Data == "strong" {
			strong = append(strong, nodeText(node))
		}

		for _, attribute := range node.Attr {
			require.NotEqual(t, "src", attribute.Key)

			if attribute.Key == "href" {
				require.Equal(t, "a", node.Data)
				require.Equal(t, literal, nodeText(node))

				hrefs = append(hrefs, attribute.Val)
			}
		}
	}

	require.Equal(t, []string{authorURL}, hrefs)
	require.Equal(t, []string{literal}, strong)
}
