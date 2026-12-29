package service

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"prism/internal/export/render/xlsx"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestDashboardExportFiles(t *testing.T) {
	t.Parallel()

	columns := []table.Column{
		{Name: "@name", Type: table.String},
		{Name: "amount", Type: table.Integer},
	}
	sheets := []xlsx.DataSheet{
		{Name: "A/B", Data: &table.Table{
			Columns: columns,
			Rows:    [][]any{{"=1+1", -1}, {"a;b\nc", nil}, {" \t+1", 2}},
		}},
		{Name: "a:b", Data: &table.Table{Columns: columns}},
	}

	body, err := renderDashboardExport(t.Context(), "csv", sheets[:1], time.UTC)
	require.NoError(t, err)

	content, bom := strings.CutPrefix(string(body), "\uFEFF")
	require.True(t, bom)

	reader := csv.NewReader(strings.NewReader(content))

	reader.Comma = ';'

	records, err := reader.ReadAll()
	require.NoError(t, err)
	require.Equal(t, [][]string{
		{"'@name", "amount"}, {"'=1+1", "-1"}, {"a;b\nc", ""}, {"' \t+1", "2"},
	}, records)

	body, err = renderDashboardExport(t.Context(), "csv", sheets[1:], time.UTC)
	require.NoError(t, err)
	require.Equal(t, "\uFEFF'@name;amount\n", string(body))

	body, err = renderDashboardExport(t.Context(), "xlsx", sheets, time.UTC)
	require.NoError(t, err)

	book, err := excelize.OpenReader(bytes.NewReader(body))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })
	require.Equal(t, []string{"A_B", "a_b_2"}, book.GetSheetList())

	rows, err := book.GetRows("A_B", excelize.Options{RawCellValue: true})
	require.NoError(t, err)
	require.Equal(t, [][]string{
		{"@name", "amount"}, {"=1+1", "-1"}, {"a;b\nc"}, {" \t+1", "2"},
	}, rows)

	formula, err := book.GetCellFormula("A_B", "A2")
	require.NoError(t, err)
	require.Empty(t, formula)

	rows, err = book.GetRows("a_b_2")
	require.NoError(t, err)
	require.Equal(t, [][]string{{"@name", "amount"}}, rows)
}
