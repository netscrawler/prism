package text

import (
	"strings"
	"testing"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestRender(t *testing.T) {
	const markdown = "**важно & срочно** и *курсив*, " +
		"[ссылка <2>](https://example.com/?a=1&b=2), " +
		"[файл](file:///tmp/report), <script>\n\n" +
		"- первый\n- второй"

	doc, err := document.Resolve(
		t.Context(),
		map[string]table.Table{
			"sales": {
				Columns: []table.Column{
					{Name: "amount", Type: table.Integer},
					{Name: "baseline", Type: table.Integer},
					{Name: "zero", Type: table.Integer},
				},
				Rows: [][]any{{120, 100, 0}},
			},
		},
		layout.Layout{Tabs: []layout.Tab{
			{Rows: []layout.Row{
				{Blocks: []layout.Block{
					{Type: layout.BlockTypeHeading, Text: "Продажи <отчёт>"},
					{Type: layout.BlockTypeTable, Table: "sales"},
					{Type: layout.BlockTypeText, Text: markdown},
				}},
				{Blocks: []layout.Block{{
					Type:    layout.BlockTypeMetric,
					Table:   "sales",
					Field:   "amount",
					Compare: "baseline",
					Label:   "Выручка",
				}}},
			}},
			{Rows: []layout.Row{{Blocks: []layout.Block{
				{
					Type:       layout.BlockTypeChart,
					Table:      "sales",
					Kind:       layout.ChartKindGauge,
					Value:      "amount",
					Min:        new(0.0),
					Max:        new(200.0),
					Thresholds: []layout.Threshold{{To: 200, Color: "blue"}},
				},
				{
					Type: layout.BlockTypeText,
					Text: "Подстановка: ${params.value}",
				},
				{
					Type:    layout.BlockTypeMetric,
					Table:   "sales",
					Field:   "amount",
					Compare: "zero",
					Label:   "Прирост <база>",
					Suffix:  " &",
				},
			}}}},
		}},
		document.PageContext{Params: map[string]any{"value": "**текст** <b>"}},
	)
	require.NoError(t, err)

	want := strings.Join([]string{
		"Продажи &lt;отчёт&gt;",
		"<b>важно &amp; срочно</b> и <i>курсив</i>, " +
			`<a href="https://example.com/?a=1&amp;b=2">ссылка &lt;2&gt;</a>, ` +
			"[файл](file:///tmp/report), &lt;script&gt;",
		"",
		"• первый",
		"• второй",
		"Выручка: 120 (+20, +20 %)",
		"Подстановка: **текст** &lt;b&gt;",
		"Прирост &lt;база&gt;: 120 &amp; (+120 &amp;)",
	}, "\n")
	require.Equal(t, want, Render(doc))
}
