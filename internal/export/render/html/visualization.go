package html

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

const (
	jsonPanel = "json"
	logsPanel = "logs"
)

// VisualizationOptions задаёт вид панели, колонки и применимые пороги и границы.
type VisualizationOptions struct {
	Kind, X, Y        string
	Size, Value       string
	State             string
	Bins              int
	Series            []layout.Series
	Warning, Critical *float64
	Min, Max          *float64
}

// Visualization хранит готовые подписи и значения без разметки и цветов документа.
type Visualization struct {
	*document.Indicator

	Warning    *float64      `json:"warning,omitzero"`
	Critical   *float64      `json:"critical,omitzero"`
	Min        *float64      `json:"min,omitzero"`
	Max        *float64      `json:"max,omitzero"`
	Kind       string        `json:"kind"`
	Column     *int          `json:"column,omitzero"`
	Statuses   []string      `json:"statuses,omitzero"`
	Columns    []string      `json:"columns,omitzero"`
	Samples    [][]any       `json:"samples,omitzero"`
	Rows       [][]string    `json:"rows,omitzero"`
	LimitNote  string        `json:"limit_note,omitempty"`
	Label      string        `json:"label,omitempty"`
	TimeZone   string        `json:"time_zone,omitempty"`
	TimeOffset int           `json:"time_offset_seconds,omitzero"`
	DateOnly   bool          `json:"date_only,omitzero"`
	Points     []Point       `json:"points,omitzero"`
	Series     []ChartSeries `json:"series,omitzero"`

	Intervals []document.Interval `json:"intervals,omitzero"`
}

// ChartSeries связывает легенду с видом и точками одного ряда.
type ChartSeries struct {
	Label  string  `json:"label"`
	As     string  `json:"as"`
	Points []Point `json:"points"`
}

// Point сохраняет исходное число либо пропуск в ряду.
type Point struct {
	X        string `json:"x"`
	Position int64  `json:"position"`
	Y        any    `json:"y"`
}

// RenderVisualization готовит представление по отдельной выборке.
func RenderVisualization(
	ctx context.Context,
	data table.Table,
	opts VisualizationOptions,
	loc *time.Location,
) (*Visualization, error) {
	block := layout.Block{Table: "data", Width: 12, Type: layout.BlockTypeChart}
	switch opts.Kind {
	case "stat", "kpi", "gauge", "bar_gauge", "sparkline":
		indicator, err := document.ResolveIndicator(
			ctx,
			data,
			opts.Kind,
			opts.Y,
		)
		if err != nil {
			return nil, err
		}

		return &Visualization{
			Kind: opts.Kind, Label: opts.Y, Indicator: indicator,
			Warning: opts.Warning, Critical: opts.Critical,
			Min: opts.Min, Max: opts.Max,
		}, nil

	case "scatter", "bubble", "heatmap", "histogram", "boxplot",
		"treemap", "sankey", "waterfall", "map", "geo_points", "geo_regions":
		columns, samples, err := document.ResolveDistribution(
			ctx,
			data,
			document.Distribution{
				Kind:  opts.Kind,
				X:     opts.X,
				Y:     opts.Y,
				Size:  opts.Size,
				Value: opts.Value,
				Bins:  opts.Bins,
			},
		)
		if err != nil {
			return nil, err
		}

		return &Visualization{
			Kind:    opts.Kind,
			Columns: columns,
			Samples: samples,
		}, nil

	case "timeline", "gantt", "calendar", "state_history":
		intervals, err := document.ResolveIntervals(
			ctx,
			data,
			document.IntervalFields{
				Kind:  opts.Kind,
				X:     opts.X,
				Y:     opts.Y,
				Value: opts.Value,
				State: opts.State,
			},
			loc,
		)
		if err != nil {
			return nil, err
		}

		result := &Visualization{Kind: opts.Kind, Intervals: intervals}
		result.setTimeZone(loc)

		return result, nil

	case "pivot":
		columns, rows, err := document.ResolvePivot(
			ctx,
			data,
			document.Distribution{
				Kind: opts.Kind, X: opts.X, Y: opts.Y, Value: opts.Value,
			},
		)
		if err != nil {
			return nil, err
		}

		return &Visualization{
			Kind:    opts.Kind,
			Columns: columns,
			Rows:    rows,
		}, nil

	case "", "table", "conditional_table":
		block.Type = layout.BlockTypeTable

	case logsPanel, jsonPanel, "events", "service_status":
		block.Type = layout.BlockTypeTable

		fields := []string{opts.X, opts.Value}

		switch opts.Kind {
		case logsPanel:
			fields = []string{opts.X, opts.Y, opts.Value}
		case jsonPanel:
			fields = []string{opts.Value}
		}

		for _, field := range fields {
			block.Columns = append(
				block.Columns,
				layout.Column{Field: field, Kind: format.Text},
			)
		}

	case string(layout.ChartKindLine):
		block.Kind = layout.ChartKindLine
		block.X = opts.X
		block.Series = []layout.Series{{Field: opts.Y}}

	case string(layout.ChartKindPie), string(layout.ChartKindDoughnut):
		block.Kind = layout.ChartKind(opts.Kind)
		block.Label, block.Value = opts.X, opts.Y

	case string(layout.ChartKindBar),
		string(layout.ChartKindArea),
		string(layout.ChartKindCombo):
		block.Kind = layout.ChartKind(opts.Kind)
		block.X = opts.X
		block.Series = opts.Series

		if block.Kind == layout.ChartKindCombo {
			block.Series = slices.Clone(opts.Series)
			for i := range block.Series {
				block.Series[i].Axis = leftField
			}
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
		result := tableVisualization(view.Table, opts, data.Columns, loc)
		if opts.Kind == "conditional_table" {
			column, statuses, err := view.Table.ThresholdStatuses(
				data.Columns,
				opts.Y,
				opts.Warning,
				opts.Critical,
			)
			if err != nil {
				return nil, err
			}

			result.Column, result.Statuses = &column, statuses
			result.Warning, result.Critical = opts.Warning, opts.Critical
		}

		return result, nil
	}

	return chartVisualization(view.Chart), nil
}

func tableVisualization(
	view *document.TableView,
	opts VisualizationOptions,
	columns []table.Column,
	loc *time.Location,
) *Visualization {
	kind := opts.Kind
	dateOnly := slices.Contains(
		columns,
		table.Column{Name: opts.X, Type: table.Date},
	)

	loc = format.ReportLocation(loc)

	result := &Visualization{
		Kind:      cmp.Or(kind, "table"),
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

		switch kind {
		case logsPanel, "events":
			stamp, ok := row[0].Raw.(time.Time)
			if !ok {
				continue
			}

			if dateOnly {
				result.Rows[i][0] = stamp.Format(time.DateOnly)
			} else {
				result.Rows[i][0] = stamp.In(loc).Format(time.RFC3339Nano)
			}

		case jsonPanel:
			result.Rows[i][0] = indentJSON(result.Rows[i][0])
		}
	}

	return result
}

func indentJSON(text string) string {
	raw := jsontext.Value(text)
	dec := jsontext.NewDecoder(
		bytes.NewReader(raw),
		jsontext.AllowDuplicateNames(true),
	)
	// Проверяем объём отступов до форматирования, чтобы не выделять квадратичный буфер.
	budget := 4096 + 4*len(text)
	for {
		if _, err := dec.ReadToken(); err != nil {
			return text
		}

		depth := dec.StackDepth()
		if depth == 0 {
			break
		}

		budget -= 2 * depth
		if depth > 32 || budget < 0 {
			return text
		}
	}

	if err := raw.Indent(jsontext.WithIndent("  ")); err != nil {
		return text
	}

	return string(raw)
}

func (view *Visualization) setTimeZone(loc *time.Location) {
	loc = format.ReportLocation(loc)

	epoch := time.Unix(0, 0).In(loc)

	view.TimeZone = cmp.Or(loc.String(), epoch.Format("-07:00"))
	_, view.TimeOffset = epoch.Zone()
}

func chartVisualization(view *document.ChartView) *Visualization {
	result := &Visualization{Kind: string(view.Kind)}
	if view.Kind == layout.ChartKindPie ||
		view.Kind == layout.ChartKindDoughnut {
		row := view.Series[0]

		result.Label = row.Title
		result.Points = make([]Point, len(row.Points))

		for i, point := range row.Points {
			result.Points[i] = Point{
				X: format.FormatValue(
					point.Label,
					view.Formats.Label,
					view.Location,
				),
				Position: int64(i),
				Y:        point.Value,
			}
		}

		return result
	}

	if view.XType == axisTime {
		result.setTimeZone(view.Location)

		result.DateOnly = view.Formats.X.Kind == format.Date
	}

	categories := chartXCategories(view)
	for _, row := range view.Series {
		points := chartPoints(view, categories, row.Points)
		if view.Kind == layout.ChartKindLine {
			result.Label, result.Points = row.Title, points

			return result
		}

		result.Series = append(result.Series, ChartSeries{
			Label: row.Title, As: cmp.Or(row.As, result.Kind), Points: points,
		})
	}

	return result
}

func chartPoints(
	view *document.ChartView,
	categories chartCategories,
	points []document.ChartPoint,
) []Point {
	result := make([]Point, 0, len(points))
	for _, point := range points {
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

		result = append(result, p)
	}

	return result
}
