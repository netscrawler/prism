package html

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	static "support_bot/assets"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestRenderChartScripts(t *testing.T) {
	const literal = `</ScRiPt><script src="https://example.test/">&</script>`

	doc := resolveCharts(t)
	first := &doc.Tabs[0].Rows[0].Blocks[0]

	first.Title = literal
	first.Chart.Series[0].Title = literal

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	var executable []*html.Node

	var data []*html.Node

	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}

		for _, attribute := range node.Attr {
			require.NotEqual(t, "src", attribute.Key)
		}

		if node.Data == "script" {
			if attr(node, "type") == "application/json" {
				data = append(data, node)
			} else {
				executable = append(executable, node)
			}
		}
	}

	require.Len(t, data, len(chartBuilders))
	require.Len(t, executable, 2)
	require.Len(t, result.ScriptHashes, 2)

	for i, source := range []string{static.ECharts, static.ChartInit} {
		script := executable[i]
		require.Equal(t, "body", script.Parent.Data)
		require.Empty(t, script.Attr)

		text := nodeText(script)
		require.Equal(t, source, text)

		digest := sha256.Sum256([]byte(text))
		require.Equal(
			t,
			"sha256-"+base64.StdEncoding.EncodeToString(digest[:]),
			result.ScriptHashes[i],
		)
	}

	want, err := json.Marshal(chartOption(first.Chart))
	require.NoError(t, err)
	require.JSONEq(t, string(want), nodeText(data[0]))

	firstChart := data[0].Parent
	require.Contains(t, firstChart.Attr, html.Attribute{Key: "data-chart"})

	canvas := elementWithAttr(t, firstChart, "class", "chart-canvas chart-s")
	require.Contains(t, canvas.Attr, html.Attribute{Key: "data-chart-canvas"})
	require.Same(t, firstChart, canvas.Parent)
	require.Equal(
		t,
		literal,
		nodeText(elementWithAttr(t, root, "class", "blk-title")),
	)
	require.Contains(t, nodeText(data[0]), `\u003c/ScRiPt\u003e`)
	elementWithAttr(t, root, "class", "chart-canvas chart-m")
	elementWithAttr(t, root, "class", "chart-canvas chart-l")
}
