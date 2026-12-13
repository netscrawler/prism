package xlsx

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestReportContents(t *testing.T) {
	t.Parallel()

	book := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	doc := reportContents()
	loc := time.FixedZone("report", 2*int(time.Hour/time.Second))
	_, err := writeReportSheets(t.Context(), book, doc, loc, nil)
	require.NoError(t, err)

	output, err := book.WriteToBuffer()
	require.NoError(t, err)

	reopened, err := excelize.OpenReader(bytes.NewReader(output.Bytes()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	assertReportCells(
		t,
		reopened,
		doc.Tabs[0].Rows[0].Blocks[0].Table.Cells[0][0],
	)
	assertReportBarsAndSparkline(t, reopened)
}

func reportContents() *document.Doc {
	money := format.Spec{Kind: format.Money}
	amount := document.Cell{
		Raw:    1500.5,
		Text:   format.FormatValue(1500.5, money, nil),
		NumFmt: format.ExcelNumFmt(money),
		Bar:    new(0.5),
		Style: document.Decoration{
			BG:     "#8FBF6A",
			FG:     "#003311",
			Bold:   true,
			Italic: true,
		},
	}
	date := time.Date(2026, 12, 12, 22, 30, 0, 0, time.UTC)
	dateSpec := format.Spec{Kind: format.DateTime}
	stamp := document.Cell{
		Raw:    date,
		Text:   format.FormatValue(date, dateSpec, nil),
		NumFmt: format.ExcelNumFmt(dateSpec),
	}
	elapsed := document.Cell{
		Raw:    -2 * time.Hour,
		Text:   "-2:00:00",
		NumFmt: "[h]:mm:ss",
	}
	rows := [][]document.Cell{{amount, stamp}, {amount, elapsed}}

	return &document.Doc{Tabs: []document.Tab{{Rows: []document.Row{
		{Blocks: []document.Block{
			{Width: 6, Table: &document.TableView{
				Columns: []layout.Column{
					{Title: "Сумма", Field: "sum", Align: "right"},
					{Title: "Время"},
				},
				Cells: rows,
				AllCells: append(
					rows[:2:2],
					[]document.Cell{{Raw: -3001.0}, {}},
				),
				BarColors: []string{"#1D4ED8"},
				Groups: []document.Group{
					{
						Title:  "Склад",
						Cells:  rows[:1],
						Totals: map[string]document.Cell{"sum": amount},
					},
					{Title: "Онлайн", Cells: rows[1:]},
				},
				Totals: map[string]document.Cell{
					"sum": amount,
				},
				LimitNote: "показано 2 из 3",
			}},
			{Width: 6, Metric: &document.MetricView{
				Label: "Выручка",
				Value: amount,
				Delta: &document.MetricDelta{
					Absolute: document.Cell{
						Text: "+100",
					},
					Relative: &document.Cell{Text: "+5 %"},
				},
				Spark: &document.SparkView{
					Points: []document.SparkPoint{{Y: 3}, {Y: 5}, {Y: 4}},
				},
			}},
		}},
		{Blocks: []document.Block{
			{Width: 6, Text: &document.TextView{
				Text: "**Сводка**\n\n- [Данные](https://example.net)",
			}},
			{Width: 6, Heading: &document.HeadingView{Text: "=1+1"}},
		}},
		{Blocks: []document.Block{{Width: 12, Divider: &document.Divider{}}}},
	}}}}
}

func assertReportCells(
	t *testing.T,
	book *excelize.File,
	amount document.Cell,
) {
	t.Helper()

	font, err := book.GetDefaultFont()
	require.NoError(t, err)
	require.Equal(t, "Arial", font)
	requireCell(t, book, "A2", "Склад")
	requireCell(t, book, "A5", "Онлайн")
	requireCell(t, book, "A8", "показано 2 из 3")
	requireCell(t, book, "M3", "13.12.2026 00:30")
	requireCell(t, book, "M6", "-2:00:00")
	requireCell(t, book, "Y1", "Выручка")
	requireCell(t, book, "Y3", "+100 (+5 %)")
	requireCell(t, book, "A10", "Сводка\n\n• Данные")
	requireCell(t, book, "Y10", "=1+1")

	assertReportDate(t, book)

	value, err := book.GetCellValue(reportSheet, "A3")
	require.NoError(t, err)

	localized := strings.NewReplacer(",", "\u00a0", ".", ",").Replace(value)
	require.Equal(t, amount.Text, localized)

	raw, err := book.GetCellValue(
		reportSheet,
		"A3",
		excelize.Options{RawCellValue: true},
	)
	require.NoError(t, err)
	require.Equal(t, "1500.5", raw)

	id, err := book.GetCellStyle(reportSheet, "A3")
	require.NoError(t, err)

	other, err := book.GetCellStyle(reportSheet, "A6")
	require.NoError(t, err)
	require.Equal(t, id, other)

	style, err := book.GetStyle(id)
	require.NoError(t, err)
	require.Equal(t, []string{"8FBF6A"}, style.Fill.Color)
	require.Equal(t, "Arial", style.Font.Family)
	require.True(t, style.Font.Bold && style.Font.Italic)
	require.Equal(t, "right", style.Alignment.Horizontal)
	require.NotNil(t, style.CustomNumFmt)
	require.Equal(t, amount.NumFmt, *style.CustomNumFmt)

	formula, err := book.GetCellFormula(reportSheet, "Y10")
	require.NoError(t, err)
	require.Empty(t, formula)
}

func assertReportDate(t *testing.T, book *excelize.File) {
	t.Helper()

	raw, err := book.GetCellValue(
		reportSheet, "M3", excelize.Options{RawCellValue: true},
	)
	require.NoError(t, err)

	serial, err := strconv.ParseFloat(raw, 64)
	require.NoError(t, err)

	localClock, err := excelize.ExcelDateToTime(serial, false)
	require.NoError(t, err)
	require.Equal(t, "2026-12-13 00:30", localClock.Format("2006-01-02 15:04"))
}

func assertReportBarsAndSparkline(t *testing.T, book *excelize.File) {
	t.Helper()

	rules, err := book.GetConditionalFormats(reportSheet)
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.Len(t, rules["A3:A3 A6:A6"], 1)

	rule := rules["A3:A3 A6:A6"][0]
	require.True(t, rule.BarSolid)
	require.Equal(t, "#1D4ED8", rule.BarColor)
	require.Equal(t, "-3001", rule.MinValue)
	require.Equal(t, "3001", rule.MaxValue)

	requireCell(t, book, "A14", "")

	for i, cell := range []string{"A14", "A15", "A16"} {
		value, err := book.GetCellValue(
			reportSheet,
			cell,
			excelize.Options{RawCellValue: true},
		)
		require.NoError(t, err)
		require.Equal(t, []string{"3", "5", "4"}[i], value)
	}

	sheet, exists := book.Pkg.Load("xl/worksheets/sheet1.xml")
	require.True(t, exists)

	rawXML, ok := sheet.([]byte)
	require.True(t, ok)
	require.Contains(t, string(rawXML), "<x14:sparkline>")
	require.Contains(t, string(rawXML), "Отчёт&#39;!A14:A16</xm:f>")
	require.Contains(t, string(rawXML), "<xm:sqref>AK3</xm:sqref>")
}

func TestReportRejectsTextPastExcelLimit(t *testing.T) {
	t.Parallel()

	book := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	doc := &document.Doc{Tabs: []document.Tab{{Rows: []document.Row{{
		Blocks: []document.Block{{Width: 12, Text: &document.TextView{
			Text: strings.Repeat("📈", excelize.TotalCellChars/2+1),
		}}},
	}}}}}
	_, err := writeReportSheets(t.Context(), book, doc, nil, nil)
	require.ErrorIs(t, err, excelize.ErrCellCharsLength)
}
