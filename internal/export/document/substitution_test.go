package document

import (
	"testing"
	"time"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestResolveSubstitutions(t *testing.T) {
	run := time.Date(2026, 12, 13, 22, 30, 0, 0, time.UTC)
	tables := map[string]table.Table{
		"sales": {
			Columns: []table.Column{{Name: "amount", Type: table.Integer}},
			Rows:    [][]any{{1250}},
		},
		"за месяц": {
			Columns: []table.Column{{Name: "amount", Type: table.Number}},
			Rows:    [][]any{{12.5}},
		},
		"params": {},
	}
	input := layout.Layout{
		Page: layout.Page{
			Title:  "Заголовок страницы",
			Header: "📊 ${report.title} от ${run.time}",
			Footer: "Период с ${period_from} по ${period_to}",
		},
		Rows: []layout.Row{{Blocks: []layout.Block{
			{
				Type: layout.BlockTypeHeading,
				Text: "${params.city} / ${size(tables.params)}",
			},
			{
				Type: layout.BlockTypeText,
				Text: `💬 ${sales[0].amount} и ${tables["за месяц"][0].amount} ${{"key": ["}"]}["key"][0]}${null}!`,
			},
		}}},
	}

	doc, err := Resolve(t.Context(), tables, input, PageContext{
		PeriodFrom: run.Add(-2 * time.Hour),
		PeriodTo:   run,
		Params:     map[string]any{"city": "Москва"},
		Title:      "Отчёт",
		RunTime:    run,
		Location:   time.FixedZone("report", 2*3600),
	})
	require.NoError(t, err)
	require.Equal(t, "Заголовок страницы", doc.Page.Title)
	require.Equal(t, "📊 Отчёт от 14.12.2026 00:30", doc.Page.Header)
	require.Equal(
		t,
		"Период с 13.12.2026 22:30 по 14.12.2026 00:30",
		doc.Page.Footer,
	)

	blocks := doc.Tabs[0].Rows[0].Blocks
	require.Equal(t, "Москва / 0", blocks[0].Heading.Text)
	require.Equal(t, "💬 1 250 и 12,50 }!", blocks[1].Text.Text)
}

func TestMarkdownReplacesOnlyGeneratedMarkers(t *testing.T) {
	const (
		authored = "\x000\x01"
		value    = "\x002\x01"
		source   = authored + " **${params.first}** ${params.second}"
	)

	state := resolver{pageCtx: PageContext{Params: map[string]any{
		"first":  value,
		"second": "конец",
	}}}

	text, err := state.interpolateMarkdown(t.Context(), source)
	require.NoError(t, err)
	require.Equal(t, authored+" **"+value+"** конец", text.Text)
	require.Equal(t, []MarkdownBlock{
		{Kind: "paragraph", Items: [][]MarkdownInline{{
			{Kind: "text", Text: authored + " "},
			{Kind: "strong", Text: value},
			{Kind: "text", Text: " конец"},
		}}},
	}, text.Markdown())
}

func TestResolveSubstitutionErrors(t *testing.T) {
	const (
		private  = "private-value"
		template = "${int(params.private)}"
		path     = "/nodes/3/properties/layout"
	)

	for _, tt := range []struct {
		name   string
		layout layout.Layout
		path   string
	}{
		{"header", layout.Layout{Page: layout.Page{Header: template}}, path + "/page/header"},
		{"footer", layout.Layout{Page: layout.Page{Footer: template}}, path + "/page/footer"},
		{"block", layout.Layout{Tabs: []layout.Tab{{Rows: []layout.Row{{Blocks: []layout.Block{
			{Type: layout.BlockTypeText, Text: template},
		}}}}}}, path + "/tabs/0/rows/0/blocks/0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := Resolve(t.Context(), nil, tt.layout, PageContext{
				NodeIndex: 3,
				Params:    map[string]any{"private": private},
			})
			require.Nil(t, doc)

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, RenderFailed, failure.Code)
			require.Equal(t, tt.path, failure.Path)
			require.NotContains(t, err.Error(), private)
			require.NotContains(t, err.Error(), "params")
		})
	}
}
