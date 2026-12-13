package xlsx

import (
	"fmt"
	"math"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"

	"github.com/xuri/excelize/v2"
)

type columnSpan struct {
	first int
	width int
}

func blockSpan(offset, width, grid int) columnSpan {
	first := offset * grid / layout.GridWidth
	last := (offset + width) * grid / layout.GridWidth

	return columnSpan{first: first + 1, width: last - first}
}

func sheetGrid(tab document.Tab) (int, error) {
	for grid := reportGrid; ; grid = min(grid*2, excelize.MaxColumns) {
		err := checkGrid(tab, grid)
		if err == nil || grid == excelize.MaxColumns {
			return grid, err
		}
	}
}

func checkGrid(tab document.Tab, grid int) error {
	for _, row := range tab.Rows {
		offset := 0
		for _, block := range row.Blocks {
			if block.Width < 1 || block.Width > layout.GridWidth-offset {
				return fmt.Errorf(
					"invalid xlsx grid width for block %q",
					block.ID,
				)
			}

			span := blockSpan(offset, block.Width, grid)
			if block.Table != nil && len(block.Table.Columns) != 0 &&
				tableSpans(block.Table.Columns, span, grid) == nil {
				return fmt.Errorf("xlsx grid cannot fit block %q", block.ID)
			}

			offset += block.Width
		}
	}

	return nil
}

func tableSpans(
	columns []layout.Column,
	block columnSpan,
	grid int,
) []columnSpan {
	if len(columns) > block.width {
		return nil
	}

	shares := layout.ColumnWidths(columns)
	spans := make([]columnSpan, len(columns))
	remaining := block.width

	for i, share := range shares {
		ideal := share * float64(block.width) / 100

		shares[i] = ideal
		spans[i].width = max(1, int(ideal))

		remaining -= spans[i].width
	}

	// Допуск измеряется в исходных колонках, даже если лист пришлось уплотнить.
	tolerance := float64(grid) / reportGrid
	first := block.first

	for i := range spans {
		width := spans[i].width
		ideal := shares[i]

		switch {
		case remaining > 0 && float64(width+1)-ideal <= tolerance:
			width++

			remaining--

		case remaining < 0:
			lowest := max(1, int(math.Ceil(ideal-tolerance)))
			shrink := min(-remaining, max(0, width-lowest))

			width -= shrink

			remaining += shrink
		}

		spans[i] = columnSpan{first: first, width: width}

		first += width
	}

	if remaining != 0 {
		return nil
	}

	return spans
}
