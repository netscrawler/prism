// Package xlsx формирует книгу Excel из разрешённого документа.
package xlsx

import (
	"context"
	"fmt"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"

	"github.com/xuri/excelize/v2"
)

const (
	// Excelize округляет стандартные 15 пунктов строки до 18 пикселей.
	rowPixels = 18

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
	book        *excelize.File
	sheet       string
	grid        int
	location    *time.Location
	styles      map[cellStyle]int
	sparks      []reportSpark
	charts      []nativeChart
	chartImages map[string][]byte
}

func writeReportSheets(
	ctx context.Context,
	book *excelize.File,
	doc *document.Doc,
	location *time.Location,
	chartImages map[string][]byte,
) ([]nativeChart, error) {
	if err := book.SetDefaultFont(bookFont); err != nil {
		return nil, fmt.Errorf("set xlsx workbook font: %w", err)
	}

	tabs := doc.Tabs
	if len(tabs) == 0 {
		tabs = []document.Tab{{}}
	}

	styles := make(map[cellStyle]int)

	var charts []nativeChart

	for i, tab := range tabs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		grid, err := sheetGrid(tab)
		if err != nil {
			return nil, err
		}

		sheet, err := addSheet(book, tab.Title, reportSheet, i)
		if err != nil {
			return nil, fmt.Errorf("create xlsx report sheet: %w", err)
		}

		last, err := excelize.ColumnNumberToName(grid)
		if err != nil {
			return nil, err
		}

		width := reportGridColumnWidth(grid)
		if err := book.SetColWidth(sheet, "A", last, width); err != nil {
			return nil, fmt.Errorf("set xlsx grid width: %w", err)
		}

		writer := reportWriter{
			book:  book,
			sheet: sheet,
			grid:  grid,
			location: format.ReportLocation(
				location,
			),
			styles:      styles,
			charts:      charts,
			chartImages: chartImages,
		}
		if err := writer.writeRows(ctx, tab.Rows); err != nil {
			return nil, err
		}

		charts = writer.charts
	}

	return charts, nil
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

			nextRow = max(nextRow, endRow, firstRow+heightRows(block.HeightPX))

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
	if block.Chart != nil {
		if def, ok := layout.ChartDefinition(block.Chart.Kind); ok {
			endRow := row + chartRows(block)
			if !def.Native {
				return endRow, w.writeChartPicture(block, row, span)
			}

			w.charts = append(
				w.charts,
				nativeChart{
					block: block,
					sheet: w.sheet,
					row:   row,
					span:  span,
					grid:  w.grid,
				},
			)

			return endRow, nil
		}
	}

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
		return row + chartRows(block), nil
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

func heightRows(px int) int { return (px + rowPixels - 1) / rowPixels }

func chartRows(block document.Block) int {
	if block.HeightPX > 0 {
		return heightRows(block.HeightPX)
	}

	switch block.Chart.Height {
	case "s":
		return reportChartSmall
	case "l":
		return reportChartLarge
	default:
		return reportChartMedium
	}
}

func reportGridColumnWidth(grid int) float64 {
	return max(0.125, reportColumnSize*reportGrid/float64(grid))
}
