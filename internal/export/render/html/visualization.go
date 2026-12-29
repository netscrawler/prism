package html

import (
	"context"
	"errors"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

// Visualization хранит готовые подписи и значения без разметки и цветов документа.
type Visualization struct {
	Kind       string     `json:"kind"`
	Columns    []string   `json:"columns,omitzero"`
	Rows       [][]string `json:"rows,omitzero"`
	LimitNote  string     `json:"limit_note,omitempty"`
	Label      string     `json:"label,omitempty"`
	TimeZone   string     `json:"time_zone,omitempty"`
	TimeOffset int        `json:"time_offset_seconds,omitzero"`
	DateOnly   bool       `json:"date_only,omitzero"`
	Points     []Point    `json:"points,omitzero"`
}

// Point сохраняет исходное число либо пропуск в ряду.
type Point struct {
	X        string `json:"x"`
	Position int64  `json:"position"`
	Y        any    `json:"y"`
}

// RenderVisualization применяет к отдельной выборке правила блока отчёта.
func RenderVisualization(
	ctx context.Context,
	data table.Table,
	kind, x, y string,
	loc *time.Location,
) (*Visualization, error) {
	block := layout.Block{Table: "data", Width: 12}
	switch kind {
	case "", "table":
		block.Type = layout.BlockTypeTable
	case string(layout.ChartKindLine):
		block.Type = layout.BlockTypeChart
		block.ChartOptions = layout.ChartOptions{
			Kind:   layout.ChartKindLine,
			X:      x,
			Series: []layout.Series{{Field: y}},
		}

	default:
		return nil, errors.New("неизвестный вид визуализации")
	}

	doc, err := document.Resolve(
		ctx,
		map[string]table.Table{block.Table: data},
		layout.Layout{
			Rows: []layout.Row{{Blocks: []layout.Block{block}}},
		},
		document.PageContext{Location: loc},
	)
	if err != nil {
		return nil, err
	}

	view := doc.Tabs[0].Rows[0].Blocks[0]
	if view.Table != nil {
		return tableVisualization(view.Table), nil
	}

	return lineVisualization(view.Chart), nil
}

func tableVisualization(view *document.TableView) *Visualization {
	result := &Visualization{
		Kind:      "table",
		Columns:   make([]string, len(view.Columns)),
		Rows:      make([][]string, len(view.Cells)),
		LimitNote: view.LimitNote,
	}
	for i, column := range view.Columns {
		result.Columns[i] = column.Title
	}

	for i, row := range view.Cells {
		result.Rows[i] = make([]string, len(row))
		for j, cell := range row {
			result.Rows[i][j] = cell.Text
		}
	}

	return result
}

func lineVisualization(view *document.ChartView) *Visualization {
	row := view.Series[0]
	categories := chartXCategories(view)
	result := &Visualization{
		Kind:   string(view.Kind),
		Label:  row.Title,
		Points: make([]Point, 0, len(row.Points)),
	}

	if view.XType == axisTime {
		loc := format.ReportLocation(view.Location)

		result.TimeZone = loc.String()
		_, result.TimeOffset = time.Unix(0, 0).In(loc).Zone()
		result.DateOnly = view.Formats.X.Kind == format.Date
	}

	for _, point := range row.Points {
		p := Point{Y: point.Y}
		switch coordinate := xCoordinate(view, categories, point.X).(type) {
		case int:
			p.Position = int64(coordinate)
			p.X = categories.labels[coordinate]

		case int64:
			p.Position = coordinate
			p.X = format.FormatValue(point.X, view.Formats.X, view.Location)

		default:
			continue
		}

		result.Points = append(result.Points, p)
	}

	return result
}
