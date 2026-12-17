package document

import (
	"testing"
	"time"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestDocumentClickMapUsesShownTableRows(t *testing.T) {
	t.Parallel()

	input := clickTestTable()

	input.Columns = append(
		input.Columns,
		table.Column{Name: "day", Type: table.Date},
	)

	day := time.Date(2026, 3, 19, 0, 0, 0, 0, time.FixedZone("MSK", 3*60*60))

	for i := range input.Rows {
		input.Rows[i] = append(input.Rows[i], day)
	}

	options := layout.TableOptions{
		Columns: []layout.Column{{Field: "name"}},
		Sort:    []layout.Sort{{Field: "name"}},
		Limit:   new(2),
	}
	view := layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
		{
			ID:           "select",
			Type:         layout.BlockTypeTable,
			Table:        "records",
			Width:        12,
			TableOptions: options,
			OnClick: &layout.OnClick{
				Action: "open_report",
				Report: "details",
				Params: map[string]string{"record": "id", "day": "day"},
			},
		},
		{
			ID:           "no_action",
			Type:         layout.BlockTypeTable,
			Table:        "records",
			Width:        12,
			TableOptions: options,
		},
	}}}}

	doc, err := ResolveDashboard(
		t.Context(),
		map[string]table.Table{"records": input},
		view,
		PageContext{},
	)
	require.NoError(t, err)

	clicks, err := doc.ClickMap()
	require.NoError(t, err)
	require.Equal(t, ClickMap{
		"select": {
			Action: layout.OnClick{
				Action: "open_report",
				Report: "details",
				Params: map[string]string{"record": "id", "day": "day"},
			},
			Rows: []map[string]any{
				{"id": int64(21), "day": "2026-03-19"},
				{"id": int64(32), "day": "2026-03-19"},
			},
		},
	}, clicks)
}

func TestDocumentClickMapStoresResolvedChartURL(t *testing.T) {
	t.Parallel()

	view := layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
		{
			ID:    "links",
			Type:  layout.BlockTypeChart,
			Table: "records",
			Width: 12,
			OnClick: &layout.OnClick{
				Action: "url",
				URL:    "https://example.test/items/${row.id}",
			},
			Kind:    layout.ChartKindBar,
			X:       "name",
			Value:   "id",
			SplitBy: "unused",
		},
	}}}}
	doc, err := ResolveDashboard(
		t.Context(),
		map[string]table.Table{"records": clickTestTable()},
		view,
		PageContext{},
	)
	require.NoError(t, err)

	clicks, err := doc.ClickMap()
	require.NoError(t, err)
	require.Equal(t, ClickMap{
		"links": {
			Action: layout.OnClick{Action: "url"},
			Rows: []map[string]any{
				{"url": "https://example.test/items/13"},
				{"url": "https://example.test/items/21"},
				{"url": "https://example.test/items/32"},
			},
		},
	}, clicks)
}

func clickTestTable() table.Table {
	return table.Table{
		Columns: []table.Column{
			{Name: "name", Type: table.String},
			{Name: "id", Type: table.Integer},
			{Name: "unused", Type: table.String},
		},
		Rows: [][]any{
			{"charlie", int64(13), "omit"},
			{"alpha", int64(21), "omit"},
			{"bravo", int64(32), "omit"},
		},
	}
}
