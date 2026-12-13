// Package xlsx формирует книгу Excel из разрешённого документа.
package xlsx

import (
	"context"
	"fmt"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"

	"github.com/xuri/excelize/v2"
)

const (
	reportSheet       = "Отчёт"
	reportGrid        = 48
	reportColumnSize  = 2.25
	reportRowGap      = 1
	reportMetricRows  = 3
	reportChartSmall  = 11
	reportChartMedium = 16
	reportChartLarge  = 21
)

type reportWriter struct {
	book     *excelize.File
	sheet    string
	grid     int
	location *time.Location
	styles   map[cellStyle]int
	sparks   []reportSpark
}

func writeReportSheets(
	ctx context.Context,
	book *excelize.File,
	doc *document.Doc,
	location *time.Location,
) error {
	if err := book.SetDefaultFont(bookFont); err != nil {
		return fmt.Errorf("set xlsx workbook font: %w", err)
	}

	tabs := doc.Tabs
	if len(tabs) == 0 {
		tabs = []document.Tab{{}}
	}

	styles := make(map[cellStyle]int)
	for i, tab := range tabs {
		if err := ctx.Err(); err != nil {
			return err
		}

		grid, err := sheetGrid(tab)
		if err != nil {
			return err
		}

		sheet, err := addReportSheet(book, tab.Title, i)
		if err != nil {
			return fmt.Errorf("create xlsx report sheet: %w", err)
		}

		last, err := excelize.ColumnNumberToName(grid)
		if err != nil {
			return err
		}

		width := reportColumnSize * reportGrid / float64(grid)
		if err := book.SetColWidth(sheet, "A", last, width); err != nil {
			return fmt.Errorf("set xlsx grid width: %w", err)
		}

		writer := reportWriter{
			book: book, sheet: sheet, grid: grid,
			location: format.ReportLocation(location), styles: styles,
		}
		if err := writer.writeRows(ctx, tab.Rows); err != nil {
			return err
		}
	}

	return nil
}

func (w *reportWriter) writeRows(
	ctx context.Context,
	rows []document.Row,
) error {
	firstRow := 1
	for _, row := range rows {
		offset := 0
		nextRow := firstRow

		for _, block := range row.Blocks {
			if err := ctx.Err(); err != nil {
				return err
			}

			span := blockSpan(offset, block.Width, w.grid)

			endRow, err := w.writeBlock(ctx, block, firstRow, span)
			if err != nil {
				return fmt.Errorf("write xlsx block %q: %w", block.ID, err)
			}

			nextRow = max(nextRow, endRow)

			offset += block.Width
		}

		firstRow = nextRow + reportRowGap
	}

	return w.writeSparkSources(ctx, firstRow)
}

func (w *reportWriter) writeBlock(
	ctx context.Context,
	block document.Block,
	row int,
	span columnSpan,
) (int, error) {
	if block.Title != "" {
		key := cellStyle{
			decor: document.Decoration{FG: reportMuted, Bold: true},
			wrap:  true,
		}
		if err := w.writeCell(row, span, block.Title, key); err != nil {
			return 0, err
		}

		row++
	}

	switch {
	case block.Table != nil:
		return w.writeTable(ctx, block.Table, row, span)
	case block.Metric != nil:
		return row + reportMetricRows, w.writeMetric(block.Metric, row, span)
	case block.Chart != nil:
		return row + chartRows(block.Chart.Height), nil
	case block.Heading != nil:
		key := cellStyle{decor: document.Decoration{Bold: true}, wrap: true}

		return row + 1, w.writeCell(row, span, block.Heading.Text, key)

	case block.Text != nil:
		return row + 1, w.writeCell(
			row,
			span,
			markdownText(block.Text),
			cellStyle{wrap: true},
		)

	case block.Divider != nil:
		return row + 1, w.writeCell(
			row,
			span,
			nil,
			cellStyle{border: borderDivider},
		)

	default:
		return row + 1, nil
	}
}

func chartRows(height string) int {
	switch height {
	case "s":
		return reportChartSmall
	case "l":
		return reportChartLarge
	default:
		return reportChartMedium
	}
}
