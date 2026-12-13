package layout

import "math"

// ColumnWidths возвращает долю каждой колонки таблицы в процентах.
func ColumnWidths(columns []Column) []float64 {
	widths := make([]float64, len(columns))

	var largest float64

	for i, column := range columns {
		weight := column.Width
		if weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
			weight = 1
		}

		widths[i] = weight
		largest = max(largest, weight)
	}

	var sum float64

	for i, width := range widths {
		widths[i] = width / largest

		sum += widths[i]
	}

	for i := range widths {
		widths[i] *= 100 / sum
	}

	return widths
}
