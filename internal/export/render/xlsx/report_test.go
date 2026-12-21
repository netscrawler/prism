package xlsx

import (
	"testing"

	"prism/internal/export/document"
	"prism/internal/export/layout"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestReportGrid(t *testing.T) {
	t.Parallel()

	book := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	doc := &document.Doc{Tabs: []document.Tab{{Rows: []document.Row{
		{Blocks: []document.Block{
			{Width: 4, HeightPX: 73, Text: &document.TextView{Text: "Заметка"}},
			{Width: 8, Table: &document.TableView{
				Columns: []layout.Column{
					{Title: "Левая", Width: 1},
					{Title: "Правая", Width: 2},
				},
				Cells: [][]document.Cell{
					{{Text: "A"}, {Text: "B"}},
					{{Text: "C"}, {Text: "D"}},
				},
			}},
		}},
		{
			Blocks: []document.Block{
				{Width: 12, Heading: &document.HeadingView{Text: "Далее"}},
			},
		},
	}}}}
	_, err := writeReportSheets(t.Context(), book, doc, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{reportSheet}, book.GetSheetList())
	requireCell(t, book, "A1", "Заметка")
	requireCell(t, book, "Q1", "Левая")
	requireCell(t, book, "AB1", "Правая")
	requireCell(t, book, "A4", "")
	requireCell(t, book, "A7", "Далее")

	merges, err := book.GetMergeCells(reportSheet)
	require.NoError(t, err)

	ranges := make(map[string]string, len(merges))
	for _, merge := range merges {
		ranges[merge.GetStartAxis()] = merge.GetEndAxis()
	}

	require.Equal(t, "P1", ranges["A1"])
	require.Equal(t, "AA1", ranges["Q1"])
	require.Equal(t, "AV1", ranges["AB1"])
}

func TestReportGridPreservesAllColumns(t *testing.T) {
	t.Parallel()

	book := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	columns := []layout.Column{
		{Title: "A"}, {Title: "B"}, {Title: "C"}, {Title: "D"}, {Title: "E"},
	}
	doc := &document.Doc{Tabs: []document.Tab{
		{Title: "Продажи", Rows: []document.Row{{Blocks: []document.Block{
			{Width: 1, Table: &document.TableView{Columns: columns}},
			{Width: 11, Text: &document.TextView{Text: "Соседний блок"}},
		}}}},
		{Title: "Обзор"},
	}}
	_, err := writeReportSheets(t.Context(), book, doc, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"Продажи", "Обзор"}, book.GetSheetList())

	headers, err := book.GetRows("Продажи")
	require.NoError(t, err)
	require.Len(t, headers, 1)

	var visible []string

	for _, value := range headers[0] {
		if value != "" {
			visible = append(visible, value)
		}
	}

	require.Equal(
		t,
		[]string{"A", "B", "C", "D", "E", "Соседний блок"},
		visible,
	)
}

func requireCell(t *testing.T, book *excelize.File, cell, want string) {
	t.Helper()

	value, err := book.GetCellValue(reportSheet, cell)
	require.NoError(t, err)
	require.Equal(t, want, value)
}
