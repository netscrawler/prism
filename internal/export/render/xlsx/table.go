package xlsx

import (
	"context"
	"math"
	"strconv"
	"strings"

	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/xuri/excelize/v2"
)

type rowRange struct {
	first int
	last  int
}

func (w *reportWriter) writeTable(
	ctx context.Context,
	view *document.TableView,
	row int,
	span columnSpan,
) (int, error) {
	columns := tableSpans(view.Columns, span, w.grid)
	for i, column := range columns {
		key := cellStyle{
			align: columnAlign(
				view.Columns[i].Align,
			),
			border: borderGrid,
			wrap:   true,
			decor: document.Decoration{
				BG:   reportHeader,
				FG:   reportMuted,
				Bold: true,
			},
		}
		if err := w.writeCell(
			row,
			column,
			view.Columns[i].Title,
			key,
		); err != nil {
			return 0, err
		}
	}

	writeTotals := func(totals map[string]document.Cell, label string) error {
		if len(totals) == 0 || len(columns) == 0 {
			return nil
		}

		key := cellStyle{
			border: borderGrid,
			decor:  document.Decoration{BG: reportHeader, Bold: true},
		}
		_, occupied := totals[view.Columns[0].Field]
		narrow := float64(columns[0].width)*reportGridColumnWidth(w.grid) < 9

		if label != "" && (occupied || narrow) {
			if err := w.writeTableLabel(row, span, label, key); err != nil {
				return err
			}

			label = ""
			row++
		}

		for i, column := range columns {
			field := view.Columns[i]

			key.align = columnAlign(field.Align)

			if i == 0 && label != "" {
				if err := w.writeTableLabel(
					row,
					column,
					label,
					key,
				); err != nil {
					return err
				}

				continue
			}

			if err := w.writeValue(
				row,
				column,
				totals[field.Field],
				key,
			); err != nil {
				return err
			}
		}

		row++

		return nil
	}

	groups := view.Groups
	grouped := len(groups) != 0

	if !grouped {
		groups = []document.Group{{Cells: view.Cells}}
	}

	row++

	var ranges []rowRange

	for _, group := range groups {
		if len(group.Cells) == 0 {
			continue
		}

		if grouped {
			key := cellStyle{
				decor:  document.Decoration{BG: reportHeader, Bold: true},
				border: borderGrid,
			}
			if err := w.writeCell(row, span, group.Title, key); err != nil {
				return 0, err
			}

			row++
		}

		if err := w.writeTableRows(
			ctx,
			row,
			view.Columns,
			columns,
			group.Cells,
		); err != nil {
			return 0, err
		}

		ranges = append(
			ranges,
			rowRange{first: row, last: row + len(group.Cells) - 1},
		)

		row += len(group.Cells)

		if err := writeTotals(group.Totals, group.TotalLabel); err != nil {
			return 0, err
		}
	}

	if err := writeTotals(view.Totals, view.TotalLabel); err != nil {
		return 0, err
	}

	if view.LimitNote != "" {
		key := cellStyle{decor: document.Decoration{FG: reportMuted}}
		if err := w.writeTableLabel(
			row,
			span,
			view.LimitNote,
			key,
		); err != nil {
			return 0, err
		}

		row++
	}

	return row, w.writeDataBars(ctx, view, columns, ranges)
}

func (w *reportWriter) writeTableRows(
	ctx context.Context,
	row int,
	fields []layout.Column,
	columns []columnSpan,
	cells [][]document.Cell,
) error {
	for i, values := range cells {
		if err := ctx.Err(); err != nil {
			return err
		}

		for j, cell := range values {
			key := cellStyle{
				align: columnAlign(fields[j].Align), border: borderGrid,
				wrap: true, decor: cell.Style,
			}
			if key.decor.BG == "" && i%2 == 1 {
				key.decor.BG = reportZebra
			}

			if err := w.writeValue(row+i, columns[j], cell, key); err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *reportWriter) writeTableLabel(
	row int,
	span columnSpan,
	label string,
	key cellStyle,
) error {
	// Excel не подбирает высоту автоматически у объединённых ячеек.
	width := float64(span.width) * reportGridColumnWidth(w.grid)
	lines := math.Ceil(float64(len([]rune(label))) * 1.3 / width)

	if lines > 1 {
		height, err := w.book.GetRowHeight(w.sheet, row)
		if err != nil {
			return err
		}

		if err := w.book.SetRowHeight(
			w.sheet,
			row,
			max(height, min(409, lines*15)),
		); err != nil {
			return err
		}
	}

	key.wrap = true

	return w.writeCell(row, span, label, key)
}

func (w *reportWriter) writeDataBars(
	ctx context.Context,
	view *document.TableView,
	columns []columnSpan,
	ranges []rowRange,
) error {
	if len(ranges) == 0 {
		return nil
	}

	for i, color := range view.BarColors {
		if color == "" {
			continue
		}

		extent, err := dataBarExtent(ctx, view.AllCells, i)
		if err != nil {
			return err
		}

		if extent == 0 {
			continue
		}

		ref, err := dataBarRange(columns[i].first, ranges)
		if err != nil {
			return err
		}

		opts := []excelize.ConditionalFormatOptions{
			{
				Type:     "data_bar",
				Criteria: "=",
				BarColor: hexColor(color),
				BarSolid: true,
				MinType:  "num",
				MinValue: strconv.FormatFloat(-extent, 'f', -1, 64),
				MaxType:  "num",
				MaxValue: strconv.FormatFloat(extent, 'f', -1, 64),
			},
		}
		if err := w.book.SetConditionalFormat(w.sheet, ref, opts); err != nil {
			return err
		}
	}

	return nil
}

func dataBarExtent(
	ctx context.Context,
	rows [][]document.Cell,
	column int,
) (float64, error) {
	var extent float64

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return 0, err
		}

		switch number := table.ValueKey(row[column].Raw).(type) {
		case int64:
			extent = max(extent, math.Abs(float64(number)))
		case float64:
			extent = max(extent, math.Abs(number))
		}
	}

	return extent, nil
}

func dataBarRange(column int, ranges []rowRange) (string, error) {
	refs := make([]string, len(ranges))
	for i, rows := range ranges {
		start, err := excelize.CoordinatesToCellName(column, rows.first)
		if err != nil {
			return "", err
		}

		end, err := excelize.CoordinatesToCellName(column, rows.last)
		if err != nil {
			return "", err
		}

		refs[i] = start + ":" + end
	}

	return strings.Join(refs, " "), nil
}

func columnAlign(value string) string {
	switch value {
	case "center", rightSide:
		return value
	default:
		return "left"
	}
}
