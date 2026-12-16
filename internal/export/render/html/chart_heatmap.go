package html

import (
	"reflect"
	"slices"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
)

func heatmap(chart *document.ChartView, opt option) {
	series := chart.Series[0]
	xCategories := chartXCategories(chart)
	yCategories := categories(nil, chart.Formats.Y, chart.Location)
	data := make([][]any, 0, len(series.Points))
	grid := chartInsets(chart.Legend)

	grid["containLabel"] = true
	opt["grid"] = grid

	var (
		low, high  float64
		rowIndices []int
	)

	for _, point := range series.Points {
		x := xCoordinate(chart, xCategories, point.X)
		y := yCategories.add(point.Y, chart.Formats.Y, chart.Location)

		if x == nil || point.Value == nil {
			continue
		}

		numeric := chartNumber(point.Value)
		if len(data) == 0 {
			low, high = numeric, numeric
		}

		low, high = min(low, numeric), max(high, numeric)

		data = append(data, []any{x, y, point.Value})
		if chart.Clickable {
			rowIndices = append(rowIndices, point.RowIndex)
		}
	}

	xAxis := xChartAxis(chart, xCategories, true)
	valueFormat := chartFormat(chart.Formats.Value)
	item := option{
		typeField:   "heatmap",
		nameField:   series.Title,
		dataField:   data,
		formatField: valueFormat,
		"encode":    option{"x": 0, "y": 1, tooltipField: []int{2}},
	}

	if chart.XType == axisTime {
		timeHeatmap(xAxis, item, data)
	}

	if chart.Clickable {
		item[rowIndicesField] = rowIndices
	}

	opt["xAxis"], opt["yAxis"] = xAxis, categoryAxis(yCategories, true)
	opt["visualMap"] = option{
		showField:   false,
		typeField:   "continuous",
		minField:    low,
		maxField:    high,
		"dimension": 2,
		"inRange": option{
			colorField: []string{layout.Palette[12].Hex, series.Color},
		},
		formatField: valueFormat,
	}
	opt[seriesField] = []option{item}
}

// Для шкалы времени ECharts не может вычислить ширину ячейки из категории.
func timeHeatmap(xAxis, item option, data [][]any) {
	timestamps := make([]int64, 0, len(data))
	for _, point := range data {
		if ms, ok := point[0].(int64); ok {
			timestamps = append(timestamps, ms)
		}
	}

	slices.Sort(timestamps)

	timestamps = slices.Compact(timestamps)

	interval := int64((24 * time.Hour) / time.Millisecond)
	if len(timestamps) > 1 {
		interval = timestamps[1] - timestamps[0]
		for i := 2; i < len(timestamps); i++ {
			interval = min(interval, timestamps[i]-timestamps[i-1])
		}
	}

	if len(timestamps) != 0 {
		xAxis[minField] = timestamps[0] - interval/2
		xAxis[maxField] = timestamps[len(timestamps)-1] + interval/2
	}

	item[typeField], item["heatmap_cell_ms"] = "custom", interval
}

func chartNumber(value any) float64 {
	switch numeric := value.(type) {
	case float32:
		return float64(numeric)
	case float64:
		return numeric
	default:
		return float64(reflect.ValueOf(value).Int())
	}
}
