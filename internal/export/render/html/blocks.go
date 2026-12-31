package html

import (
	"math"
	"regexp"

	"prism/internal/export/document"
	"prism/internal/export/layout"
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
	Title string
	Text  string
	Align string
}

type totalRow struct {
	Label string
	Cells []totalCell
}

func makeTotalRow(
	columns []layout.Column,
	totals map[string]document.Cell,
	label string,
) totalRow {
	row := totalRow{Label: label, Cells: make([]totalCell, len(columns))}

	for i, column := range columns {
		row.Cells[i] = totalCell{
			Title: column.Title,
			Text:  totals[column.Field].Text,
			Align: columnAlignment(column.Align),
		}
	}

	return row
}
