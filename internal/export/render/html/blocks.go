package html

import (
	"math"
	"regexp"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func cssColor(color string) string {
	if hexColor.MatchString(color) {
		return color
	}

	return ""
}

func columnAlignment(align string) string {
	switch align {
	case "center", "right":
		return align
	default:
		return "left"
	}
}

func columnWidths(columns []layout.Column) []float64 {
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

type miniBarStyle struct {
	Color    string
	Width    float64
	Negative bool
}

func miniBar(ratio *float64, colors []string, column int) *miniBarStyle {
	if ratio == nil || column >= len(colors) || math.IsNaN(*ratio) {
		return nil
	}

	color := cssColor(colors[column])
	if color == "" {
		return nil
	}

	return &miniBarStyle{
		Color:    color,
		Width:    min(math.Abs(*ratio), 1) * 50,
		Negative: *ratio < 0,
	}
}

func tableGroups(view *document.TableView) []document.Group {
	if len(view.Groups) == 0 {
		return []document.Group{{Cells: view.Cells}}
	}

	return view.Groups
}

type totalCell struct {
	Text  string
	Align string
}

func totalCells(
	columns []layout.Column,
	totals map[string]document.Cell,
) []totalCell {
	cells := make([]totalCell, len(columns))
	for i, column := range columns {
		cell, ok := totals[column.Field]
		if i == 0 && !ok {
			cell.Text = "Итого"
		}

		cells[i] = totalCell{
			Text:  cell.Text,
			Align: columnAlignment(column.Align),
		}
	}

	return cells
}
