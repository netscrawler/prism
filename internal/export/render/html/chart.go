package html

import (
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
)

type option = map[string]any

type chartBuilder func(*document.ChartView, option)

var chartBuilders = map[layout.ChartKind]chartBuilder{
	layout.ChartKindLine:     cartesian,
	layout.ChartKindArea:     cartesian,
	layout.ChartKindBar:      cartesian,
	layout.ChartKindCombo:    cartesian,
	layout.ChartKindScatter:  scatter,
	layout.ChartKindBubble:   scatter,
	layout.ChartKindPie:      slicesChart,
	layout.ChartKindDoughnut: slicesChart,
	layout.ChartKindFunnel:   slicesChart,
	layout.ChartKindTreemap:  treemap,
	layout.ChartKindHeatmap:  heatmap,
	layout.ChartKindGauge:    gauge,
	layout.ChartKindRadar:    radar,
	layout.ChartKindSankey:   sankey,
}

const (
	topField        = "top"
	minField        = "min"
	colorField      = "color"
	formatField     = "fmt"
	tooltipField    = "tooltip"
	showField       = "show"
	bottomField     = "bottom"
	centerField     = "center"
	leftField       = "left"
	dataField       = "data"
	typeField       = "type"
	maxField        = "max"
	nameField       = "name"
	valueField      = "value"
	axisTime        = "time"
	axisCategory    = "category"
	axisRight       = "right"
	itemStyle       = "itemStyle"
	seriesField     = "series"
	rowIndexField   = "row_index"
	rowIndicesField = "row_indices"
)

func chartOption(chart *document.ChartView) map[string]any {
	colors := make([]string, len(layout.Palette))
	for i, color := range layout.Palette {
		colors[i] = color.Hex
	}

	clock := option{"time_zone": "Europe/Moscow"}
	if chart.Location != nil {
		clock["time_zone"] = chart.Location.String()

		_, offset := time.Unix(0, 0).In(chart.Location).Zone()

		clock["time_offset_seconds"] = offset
	}

	opt := option{
		"animation":  false,
		colorField:   colors,
		formatField:  clock,
		tooltipField: option{"trigger": "item", "renderMode": "richText"},
		"legend":     chartLegend(chart.Legend),
		seriesField:  []option{},
	}
	if builder := chartBuilders[chart.Kind]; builder != nil {
		builder(chart, opt)
	}

	return opt
}

func chartLegend(position string) option {
	legend := option{showField: true, typeField: "scroll"}
	switch position {
	case axisRight:
		legend["orient"], legend["right"], legend[topField] = "vertical", 0, "middle"
	case topField, bottomField:
		legend[position] = 0
		legend[leftField] = centerField

	default:
		legend[showField] = false
	}

	return legend
}

func chartInsets(position string) option {
	bounds := option{topField: 18, leftField: 12, "right": 12, bottomField: 18}
	switch position {
	case topField, bottomField:
		bounds[position] = 36
	case axisRight:
		bounds[axisRight] = "30%"
	}

	return bounds
}

func chartCenter(position string) []string {
	center := []string{"50%", "50%"}
	switch position {
	case topField:
		center[1] = "55%"
	case bottomField:
		center[1] = "45%"
	case axisRight:
		center[0] = "38%"
	}

	return center
}

func chartFormat(spec format.Spec) option {
	field := option{"code": format.ExcelNumFmt(spec)}
	if spec.NullText != nil {
		field["null_text"] = *spec.NullText
	}

	return field
}

type chartCategories struct {
	labels []string
	index  map[any]int
}

func categories(
	values []any,
	spec format.Spec,
	loc *time.Location,
) chartCategories {
	categories := chartCategories{
		labels: make([]string, 0, len(values)),
		index:  make(map[any]int, len(values)),
	}
	for _, value := range values {
		categories.add(value, spec, loc)
	}

	return categories
}

func chartXCategories(chart *document.ChartView) chartCategories {
	if chart.XType == axisTime {
		return chartCategories{}
	}

	return categories(chart.Categories, chart.Formats.X, chart.Location)
}

func (c *chartCategories) add(
	value any,
	spec format.Spec,
	loc *time.Location,
) int {
	key := table.ValueKey(value)
	if index, exists := c.index[key]; exists {
		return index
	}

	index := len(c.labels)

	c.index[key] = index
	c.labels = append(c.labels, format.FormatValue(value, spec, loc))

	return index
}

func categoryAxis(c chartCategories, gap bool) option {
	return option{
		typeField:     axisCategory,
		dataField:     c.labels,
		"boundaryGap": gap,
	}
}

func xChartAxis(
	chart *document.ChartView,
	category chartCategories,
	gap bool,
) option {
	if chart.XType == axisTime {
		return option{
			typeField:   axisTime,
			formatField: chartFormat(chart.Formats.X),
		}
	}

	return categoryAxis(category, gap)
}

func xCoordinate(
	chart *document.ChartView,
	category chartCategories,
	value any,
) any {
	if chart.XType != axisTime {
		return category.index[table.ValueKey(value)]
	}

	if timestamp, ok := value.(time.Time); ok {
		return timestamp.UnixMilli()
	}

	return nil
}
