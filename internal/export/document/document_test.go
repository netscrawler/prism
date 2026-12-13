package document

import (
	"context"
	"testing"

	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
)

func TestResolveBlockError(t *testing.T) {
	rows := []layout.Row{{Blocks: []layout.Block{
		{ID: "heading", Type: layout.BlockTypeHeading, Text: "Отчёт"},
		{
			ID:    "private-name",
			Type:  layout.BlockTypeTable,
			Table: "private-data",
		},
		{Type: layout.BlockType("unknown")},
	}}}

	for _, test := range []struct {
		name   string
		layout layout.Layout
		path   string
	}{
		{
			name:   "rows",
			layout: layout.Layout{Rows: rows},
			path:   "/nodes/3/properties/layout/rows/0/blocks/1",
		},
		{
			name:   "tabs",
			layout: layout.Layout{Tabs: []layout.Tab{{ID: "one"}, {ID: "two", Rows: rows}}},
			path:   "/nodes/3/properties/layout/tabs/1/rows/0/blocks/1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc, err := Resolve(
				context.Background(),
				nil,
				test.layout,
				PageContext{NodeIndex: 3},
			)
			require.Nil(t, doc)

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "render_failed", failure.Code)
			require.Equal(t, test.path, failure.Path)
			require.NotContains(t, err.Error(), "private")
		})
	}
}

func TestResolvePage(t *testing.T) {
	input := layout.Layout{
		Page: layout.Page{Orientation: "portrait"},
		Rows: []layout.Row{{Blocks: []layout.Block{
			{
				ID:    "heading",
				Width: 12,
				Type:  layout.BlockTypeHeading,
				Text:  "Заголовок",
			},
			{ID: "text", Type: layout.BlockTypeText, Text: "Содержание"},
			{ID: "divider", Type: layout.BlockTypeDivider},
		}}},
	}

	doc, err := Resolve(
		context.Background(),
		nil,
		input,
		PageContext{Title: "Отчёт"},
	)
	require.NoError(t, err)
	require.Equal(
		t,
		layout.Page{Orientation: "portrait", Title: "Отчёт"},
		doc.Page,
	)
	require.Empty(t, input.Page.Title)
	require.Len(t, doc.Tabs, 1)
	require.Len(t, doc.Tabs[0].Rows, 1)

	blocks := doc.Tabs[0].Rows[0].Blocks
	require.Len(t, blocks, 3)
	require.Equal(t, "heading", blocks[0].ID)
	require.Equal(t, 12, blocks[0].Width)
	require.Equal(t, "Заголовок", blocks[0].Heading.Text)
	require.Equal(t, "Содержание", blocks[1].Text.Text)
	require.NotNil(t, blocks[2].Divider)
}

func TestResolveCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	doc, err := Resolve(ctx, nil, layout.Layout{}, PageContext{})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, doc)
}
