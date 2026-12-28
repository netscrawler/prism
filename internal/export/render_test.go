package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"prism/internal/export/browser"
	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

// @E05 №138.
func TestE05FirstColumnTotal(t *testing.T) {
	out := Render(t.Context(), Input{
		Formats: []layout.Format{layout.FormatHTML, layout.FormatXLSX},
		Tables: map[string]table.Table{
			"daily": {
				Columns: []table.Column{{Name: "paid", Type: table.Integer}},
				Rows: [][]any{
					{220},
					{312},
					{225},
					{386},
					{210},
					{220},
					{272},
				},
			},
		},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{{
			ID: "paid", Type: layout.BlockTypeTable, Width: 1, Table: "daily",
			Sort:  []layout.Sort{{Field: "paid", Desc: true}},
			Limit: new(3), Totals: map[string]string{"paid": "sum"},
		}}}}},
	})
	require.Empty(t, out.Errors)

	markup := string(out.Artifacts[0].Bytes)
	require.Contains(t, markup, `aria-label="Итого по 7 строкам"`)
	require.Contains(t, markup, ">Итого по 7 строкам")

	book, err := excelize.OpenReader(bytes.NewReader(out.Artifacts[1].Bytes))
	require.NoError(t, err)

	defer book.Close()

	label, err := book.GetCellValue("Отчёт", "A5")
	require.NoError(t, err)
	require.Equal(t, "Итого по 7 строкам", label)

	height, err := book.GetRowHeight("Отчёт", 5)
	require.NoError(t, err)
	require.Greater(t, height, 15.0)

	value, err := book.GetCellValue(
		"Отчёт",
		"A6",
		excelize.Options{RawCellValue: true},
	)
	require.NoError(t, err)
	require.Equal(t, "1845", value)

	kind, err := book.GetCellType("Отчёт", "A6")
	require.NoError(t, err)
	require.Contains(
		t,
		[]excelize.CellType{excelize.CellTypeNumber, excelize.CellTypeUnset},
		kind,
	)
}

func TestRenderKeepsSuccessfulFormats(t *testing.T) {
	t.Parallel()

	const unsupported layout.Format = "unsupported"

	printFailure := errors.New("test PDF failure")
	printed := 0
	out := render(t.Context(), Input{
		Formats: []layout.Format{
			layout.FormatPNG,
			layout.FormatPDF,
			layout.FormatHTML,
			unsupported,
		},
		PageContext: document.PageContext{Title: "Заказы"},
		FileName:    "../за\r\nказы",
		ReportName:  "fallback",
	}, func(_ context.Context, html []byte, pdf, png bool, ids []string, _ map[string][]string) (browser.Result, error) {
		printed++

		require.True(t, pdf && png)
		require.Empty(t, ids)
		require.Contains(t, string(html), "<title>Заказы</title>")

		return browser.Result{
			PDFError: printFailure,
			PNG:      [][]byte{[]byte("first"), []byte("second")},
		}, nil
	})

	require.Equal(t, 1, printed)
	require.Len(t, out.Errors, 2)
	require.ErrorIs(t, out.Errors[layout.FormatPDF], printFailure)
	require.ErrorContains(
		t,
		out.Errors[unsupported],
		"unsupported export format",
	)
	require.Len(t, out.Artifacts, 3)
	require.Equal(
		t,
		Artifact{
			Format:      layout.FormatPNG,
			Name:        "заказы_p01.png",
			ContentType: "image/png",
			Bytes:       []byte("first"),
		},
		out.Artifacts[0],
	)
	require.Equal(
		t,
		Artifact{
			Format:      layout.FormatPNG,
			Name:        "заказы_p02.png",
			ContentType: "image/png",
			Bytes:       []byte("second"),
		},
		out.Artifacts[1],
	)
	require.Equal(t, layout.FormatHTML, out.Artifacts[2].Format)
	require.Equal(t, "заказы.html", out.Artifacts[2].Name)
	require.Equal(t, "text/html; charset=utf-8", out.Artifacts[2].ContentType)
	require.Contains(t, string(out.Artifacts[2].Bytes), "<title>Заказы</title>")
}

func TestRenderClickFailureKeepsOtherFormats(t *testing.T) {
	t.Parallel()

	input := Input{
		Formats: []layout.Format{layout.FormatHTML, layout.FormatText},
		Tables: map[string]table.Table{
			"records": {
				Columns: []table.Column{{Name: "name", Type: table.String}},
				Rows:    [][]any{{"alpha"}},
			},
		},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
			{
				ID:    "records",
				Type:  layout.BlockTypeTable,
				Table: "records",
				Width: 12,
				OnClick: &layout.OnClick{
					Action: "filter",
					Param:  "name",
					Field:  "missing",
				},
			},
		}}}},
	}

	got := Render(t.Context(), input)
	require.Error(t, got.Errors[layout.FormatHTML])
	require.Len(t, got.Artifacts, 1)
	require.Equal(t, layout.FormatText, got.Artifacts[0].Format)

	input.Formats = []layout.Format{layout.FormatText}
	got = Render(t.Context(), input)
	require.Empty(t, got.Errors)
	require.Len(t, got.Artifacts, 1)
}

func TestRenderDashboardKeepsChartSourceIndexes(t *testing.T) {
	t.Parallel()

	got := Render(t.Context(), Input{
		Formats: []layout.Format{layout.FormatHTML},
		Tables: map[string]table.Table{
			"records": {
				Columns: []table.Column{
					{Name: "name", Type: table.String},
					{Name: "group", Type: table.String},
					{Name: "count", Type: table.Integer},
				},
				Rows: [][]any{
					{"alpha", "A", int64(1)},
					{"bravo", "B", int64(9)},
					{"charlie", "A", int64(2)},
					{"delta", "A", nil},
				},
			},
		},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
			{
				ID:      "chart",
				Type:    layout.BlockTypeChart,
				Table:   "records",
				Width:   12,
				Kind:    layout.ChartKindBar,
				SplitBy: "group",
				X:       "name",
				Value:   "count",
				OnClick: &layout.OnClick{
					Action: "filter",
					Param:  "name",
					Field:  "name",
				},
			},
		}}}},
	})
	require.Empty(t, got.Errors)
	require.Len(t, got.Artifacts, 1)

	file := got.Artifacts[0]
	require.NotEmpty(t, file.HTML.ScriptHashes)
	require.Contains(t, string(file.Bytes), `"row_indices":[0,2,3]`)
	require.Contains(t, string(file.Bytes), `"row_indices":[1]`)
	require.Equal(t, []map[string]any{
		{"name": "alpha"}, {"name": "bravo"}, {"name": "charlie"}, nil,
	}, file.HTML.ClickMap["chart"].Rows)
}

func TestRenderTextAndCSV(t *testing.T) {
	t.Parallel()

	out := Render(t.Context(), Input{
		Formats:  []layout.Format{layout.FormatText, layout.FormatCSV},
		FileName: "../сво\r\nдка",
		Tables: map[string]table.Table{
			"sales": {
				Columns: []table.Column{
					{Name: "city", Type: table.String},
					{Name: "total", Type: table.Integer},
				},
				Rows: [][]any{{"Казань", 120}},
			},
		},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
			{
				Type:     layout.BlockTypeTable,
				Table:    "sales",
				Width:    5,
				HeightPX: 480,
			},
			{
				Type:     layout.BlockTypeText,
				Text:     "**Казань**",
				Width:    4,
				HeightPX: 24,
			},
			{
				Type:    layout.BlockTypeTable,
				Table:   "sales",
				Columns: []layout.Column{{Field: "total"}},
			},
		}}}},
	})
	require.Empty(t, out.Errors)
	require.Equal(t, []Artifact{
		{
			Format:      layout.FormatText,
			Name:        "сводка.txt",
			ContentType: "text/plain; charset=utf-8",
			Bytes:       []byte("<b>Казань</b>"),
		},
		{
			Format:      layout.FormatCSV,
			Name:        "сводка_sales.csv",
			ContentType: "text/csv; charset=utf-8",
			Bytes:       []byte("\uFEFFcity;total\nКазань;120\n"),
		},
		{
			Format:      layout.FormatCSV,
			Name:        "сводка_sales_2.csv",
			ContentType: "text/csv; charset=utf-8",
			Bytes:       []byte("\uFEFFtotal\n120\n"),
		},
	}, out.Artifacts)
}

func TestRenderTextAndCSVReportResolveError(t *testing.T) {
	t.Parallel()

	out := Render(t.Context(), Input{
		Formats: []layout.Format{layout.FormatCSV, layout.FormatText},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
			{Type: layout.BlockTypeHeading, Text: "Заголовок"},
			{Type: layout.BlockTypeTable, Table: "missing"},
		}}}},
	})
	require.Empty(t, out.Artifacts)
	require.Len(t, out.Errors, 2)

	want, ok := errors.AsType[document.BlockError](out.Errors[layout.FormatCSV])
	require.True(t, ok)
	require.Equal(t, "/nodes/0/properties/layout/rows/0/blocks/1", want.Path)
	require.Equal(t, want, out.Errors[layout.FormatText])
}

func TestRenderXLSXAlongsideHTML(t *testing.T) {
	t.Parallel()

	out := Render(t.Context(), Input{
		Formats: []layout.Format{
			layout.FormatXLSX,
			layout.FormatPDF,
			layout.FormatHTML,
		},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
			{
				ID:    "summary",
				Width: 12,
				Type:  layout.BlockTypeHeading,
				Text:  "Сводка",
			},
		}}}},
		FileName: "../сво\r\nдка",
	})
	require.Len(t, out.Errors, 1)
	require.ErrorContains(t, out.Errors[layout.FormatPDF], "Chromium pool")
	require.Len(t, out.Artifacts, 2)

	workbook := out.Artifacts[0]
	require.Equal(t, layout.FormatXLSX, workbook.Format)
	require.Equal(t, "сводка.xlsx", workbook.Name)
	require.Equal(
		t,
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		workbook.ContentType,
	)

	book, err := excelize.OpenReader(bytes.NewReader(workbook.Bytes))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })
	require.Equal(t, []string{"Отчёт"}, book.GetSheetList())

	cell, err := book.GetCellValue("Отчёт", "A1")
	require.NoError(t, err)
	require.Equal(t, "Сводка", cell)
	require.Equal(t, layout.FormatHTML, out.Artifacts[1].Format)
	require.Contains(t, string(out.Artifacts[1].Bytes), "Сводка")
}

func TestRenderKeepsHTMLIfXLSXFails(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("x", excelize.TotalCellChars+1)
	out := Render(t.Context(), Input{
		Formats: []layout.Format{layout.FormatXLSX, layout.FormatHTML},
		Layout: layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{{
			ID: "note", Width: 12, Type: layout.BlockTypeText, Text: text,
		}}}}},
		ReportName: "report",
	})
	require.Len(t, out.Errors, 1)
	require.ErrorIs(
		t,
		out.Errors[layout.FormatXLSX],
		excelize.ErrCellCharsLength,
	)
	require.Len(t, out.Artifacts, 1)
	require.Equal(t, "report.html", out.Artifacts[0].Name)
	require.Contains(t, string(out.Artifacts[0].Bytes), text)
}

func TestRenderAddsFullPaginationErrorPath(t *testing.T) {
	t.Parallel()

	out := render(t.Context(), Input{
		Formats: []layout.Format{
			layout.FormatHTML,
			layout.FormatPDF,
			layout.FormatPNG,
		},
		PageContext: document.PageContext{NodeIndex: 2},
		ReportName:  "orders",
	}, func(context.Context, []byte, bool, bool, []string, map[string][]string) (browser.Result, error) {
		return browser.Result{}, fmt.Errorf(
			"paginate: %w",
			&browser.PaginationError{
				Code:  "block_too_tall",
				Path:  "/tabs/0/rows/2/blocks/1",
				Block: "oversized",
			},
		)
	})

	require.Len(t, out.Artifacts, 1)
	require.Equal(t, "orders.html", out.Artifacts[0].Name)
	require.Len(t, out.Errors, 2)

	for _, format := range []layout.Format{layout.FormatPDF, layout.FormatPNG} {
		var failure document.BlockError

		require.ErrorAs(t, out.Errors[format], &failure)
		require.Equal(t, "block_too_tall", failure.Code)
		require.Equal(
			t,
			"/nodes/2/properties/layout/tabs/0/rows/2/blocks/1",
			failure.Path,
		)
	}
}

func TestRenderHTMLWithoutChromium(t *testing.T) {
	t.Parallel()

	out := Render(t.Context(), Input{
		Formats:    []layout.Format{layout.FormatHTML, layout.FormatPDF},
		ReportName: "orders",
	})

	require.Len(t, out.Artifacts, 1)
	require.Equal(t, "orders.html", out.Artifacts[0].Name)
	require.Len(t, out.Errors, 1)
	require.ErrorContains(t, out.Errors[layout.FormatPDF], "Chromium pool")
}
