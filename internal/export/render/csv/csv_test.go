package csv

import (
	"context"
	"encoding/csv"
	"strings"
	"testing"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestRenderTables(t *testing.T) {
	const sourceName = "../продажи"

	source := table.Table{
		Columns: []table.Column{
			{Name: "region", Type: table.String},
			{Name: "amount", Type: table.Integer},
			{Name: "label", Type: table.String},
		},
		Rows: [][]any{
			{"А", 1, nil},
			{"Б", 3, "Москва; \"центр\"\nофис"},
			{"А", 4, "Казань"},
		},
	}
	doc, err := document.Resolve(
		t.Context(),
		map[string]table.Table{
			sourceName:  source,
			"продажи":   source,
			"продажи_2": source,
		},
		layout.Layout{Tabs: []layout.Tab{
			{Rows: []layout.Row{{Blocks: []layout.Block{
				{
					Type:  layout.BlockTypeTable,
					Table: sourceName,
					Columns: []layout.Column{
						{
							Field:    "label",
							Title:    "Город",
							NullText: new("—"),
						},
						{Field: "amount", Prefix: "Σ "},
					},
					Sort:    []layout.Sort{{Field: "amount", Desc: true}},
					GroupBy: "region",
					Totals:  map[string]string{"amount": "sum"},
					Limit:   new(1),
				},
				{Type: layout.BlockTypeHeading, Text: "Отчёт"},
			}}}},
			{Rows: []layout.Row{{Blocks: []layout.Block{
				{
					Type:    layout.BlockTypeTable,
					Table:   "продажи",
					Columns: []layout.Column{{Field: "label"}},
				},
				{Type: layout.BlockTypeTable, Table: "продажи_2"},
			}}}},
		}},
		document.PageContext{},
	)
	require.NoError(t, err)

	files, err := Render(t.Context(), doc, "сводка")
	require.NoError(t, err)
	require.Len(t, files, 3)
	require.Equal(t, "сводка_продажи.csv", files[0].Name)
	require.Equal(t, "сводка_продажи_3.csv", files[1].Name)
	require.Equal(t, "сводка_продажи_2.csv", files[2].Name)
	require.Equal(t, [][]string{
		{"Город", "amount"},
		{"Казань", "Σ 4"},
		{"—", "Σ 1"},
		{"Москва; \"центр\"\nофис", "Σ 3"},
	}, csvRows(t, files[0]))
	require.Equal(t, [][]string{
		{"label"},
		{""},
		{"Москва; \"центр\"\nофис"},
		{"Казань"},
	}, csvRows(t, files[1]))
}

func TestRenderCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	files, err := Render(ctx, &document.Doc{}, "report")
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, files)
}

func csvRows(t *testing.T, file File) [][]string {
	t.Helper()

	content, hasBOM := strings.CutPrefix(string(file.Bytes), "\uFEFF")
	require.True(t, hasBOM)

	reader := csv.NewReader(strings.NewReader(content))

	reader.Comma = ';'

	rows, err := reader.ReadAll()
	require.NoError(t, err)

	return rows
}
