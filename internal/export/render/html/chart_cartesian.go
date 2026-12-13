package html

import (
	"maps"
	"slices"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
)

func cartesian(chart *document.ChartView, opt option) {
	categories := chartXCategories(chart)
	grid := chartInsets(chart.Legend)

	grid["containLabel"] = true
	opt["grid"] = grid
	opt[tooltipField] = option{"trigger": "axis", "renderMode": "richText"}

	combo := chart.Kind == layout.ChartKindCombo
	bar := chart.Kind == layout.ChartKindBar || combo
	domain := xChartAxis(chart, categories, bar)
	measures := []option{{typeField: valueField}}

	if combo {
		measures = []option{
			{typeField: valueField, "position": leftField, showField: false},
			{typeField: valueField, "position": axisRight, showField: false},
		}
	}

	series := make([]option, 0, len(chart.Series))
	stackDomain := stackedTimeDomain(chart)

	for _, row := range chart.Series {
		valueFormat := row.Format
		if valueFormat.Kind == "" {
			valueFormat = chart.Formats.Y
		}

		item := cartesianSeries(
			chart,
			row,
			categories,
			valueFormat,
			stackDomain,
		)
		axisIndex := 0

		if combo {
			if row.Axis == axisRight {
				axisIndex = 1
			}

			item["yAxisIndex"] = axisIndex
			measures[axisIndex][showField] = true
		}

		if measures[axisIndex][formatField] == nil {
			measures[axisIndex][formatField] = chartFormat(valueFormat)
		}

		series = append(series, item)
	}

	opt["xAxis"], opt["yAxis"] = domain, measures
	if chart.Horizontal {
		opt["xAxis"], opt["yAxis"] = measures, domain
	}

	opt[seriesField] = series
}

func cartesianSeries(
	chart *document.ChartView,
	series document.Series,
	categories chartCategories,
	valueFormat format.Spec,
	stackDomain []int64,
) option {
	var kind string

	switch chart.Kind {
	case layout.ChartKindBar:
		kind = "bar"
	case layout.ChartKindCombo:
		kind = series.As
	default:
		kind = "line"
	}

	data := cartesianData(chart, series, categories, stackDomain)

	encode := option{"x": 0, "y": 1, tooltipField: []int{1}}
	if chart.Horizontal {
		encode["x"], encode["y"] = 1, 0
	}

	item := plottedSeries(kind, series, data, chartFormat(valueFormat))

	item["encode"] = encode

	if chart.Kind == layout.ChartKindArea {
		item["areaStyle"] = option{}
	}

	if chart.Stacked {
		item["stack"] = "total"
	}

	return item
}

// ECharts складывает ряды на временной оси по индексам. Каждый ряд получает
// одинаковые даты с учётом повторов, а пропущенные значения остаются пустыми.
func stackedTimeDomain(chart *document.ChartView) []int64 {
	if !chart.Stacked || chart.XType != axisTime || len(chart.Series) < 2 {
		return nil
	}

	counts := make(map[int64]int)
	for _, row := range chart.Series {
		repeats := make(map[int64]int)
		for _, point := range row.Points {
			if date, ok := point.X.(time.Time); ok {
				ms := date.UnixMilli()
				repeats[ms]++

				counts[ms] = max(counts[ms], repeats[ms])
			}
		}
	}

	domain := make([]int64, 0, len(counts))
	for _, ms := range slices.Sorted(maps.Keys(counts)) {
		for range counts[ms] {
			domain = append(domain, ms)
		}
	}

	return domain
}

func cartesianData(
	chart *document.ChartView,
	series document.Series,
	categories chartCategories,
	stackDomain []int64,
) [][]any {
	if stackDomain != nil {
		return stackedTimePoints(series, stackDomain)
	}

	data := make([][]any, 0, len(series.Points))
	for _, point := range series.Points {
		if x := xCoordinate(chart, categories, point.X); x != nil {
			data = append(data, []any{x, point.Y})
		}
	}

	return data
}

func stackedTimePoints(series document.Series, domain []int64) [][]any {
	points := make(map[int64][]any)
	for _, point := range series.Points {
		if date, ok := point.X.(time.Time); ok {
			ms := date.UnixMilli()

			points[ms] = append(points[ms], point.Y)
		}
	}

	data := make([][]any, 0, len(domain))
	for _, ms := range domain {
		var value any

		if row := points[ms]; len(row) != 0 {
			value, points[ms] = row[0], row[1:]
		}

		data = append(data, []any{ms, value})
	}

	return data
}

func scatter(chart *document.ChartView, opt option) {
	categories := chartXCategories(chart)
	grid := chartInsets(chart.Legend)

	grid["containLabel"] = true
	opt["grid"] = grid
	opt["xAxis"] = xChartAxis(chart, categories, false)
	opt["yAxis"] = option{
		typeField:   valueField,
		formatField: chartFormat(chart.Formats.Y),
	}

	series := make([]option, 0, len(chart.Series))

	var sizeMax float64

	if chart.Kind == layout.ChartKindBubble {
		for _, row := range chart.Series {
			for _, point := range row.Points {
				if point.Size != nil {
					sizeMax = max(sizeMax, chartNumber(point.Size))
				}
			}
		}
	}

	for _, row := range chart.Series {
		item := scatterSeries(chart, row, categories)
		if sizeMax > 0 {
			item["bubble_size_max"] = sizeMax
		}

		series = append(series, item)
	}

	opt[seriesField] = series
}

func scatterSeries(
	chart *document.ChartView,
	series document.Series,
	categories chartCategories,
) option {
	data := make([][]any, 0, len(series.Points))
	bubble := chart.Kind == layout.ChartKindBubble

	for _, point := range series.Points {
		x := xCoordinate(chart, categories, point.X)
		if x == nil {
			continue
		}

		item := []any{x, point.Y}
		if bubble {
			item = append(item, point.Size)
		}

		data = append(data, item)
	}

	encode := option{"x": 0, "y": 1}
	tooltip := []int{1}
	formats := []option{chartFormat(chart.Formats.Y)}

	if chart.XType == axisTime {
		tooltip = []int{0, 1}
		formats = []option{chartFormat(chart.Formats.X), formats[0]}
	} else {
		encode["itemName"] = 0
	}

	if bubble {
		tooltip = append(tooltip, 2)
		formats = append(formats, chartFormat(chart.Formats.Size))
	}

	encode[tooltipField] = tooltip

	item := plottedSeries("scatter", series, data, formats)

	item["encode"] = encode

	return item
}

func plottedSeries(
	kind string,
	series document.Series,
	data, formatting any,
) option {
	return option{
		typeField:   kind,
		nameField:   series.Title,
		itemStyle:   option{colorField: series.Color},
		dataField:   data,
		formatField: formatting,
	}
}
