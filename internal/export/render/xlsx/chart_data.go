package xlsx

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/xuri/excelize/v2"
)

type chartColumn struct {
	heading any
	values  []any
	visible bool
}

type chartColumns struct {
	columns []chartColumn
	rows    int
}

func (c *chartColumns) headers() []any {
	headers := make([]any, len(c.columns))
	for i, col := range c.columns {
		headers[i] = col.heading
	}

	return headers
}

func (c *chartColumns) hideTechnicalColumns(
	stream *excelize.StreamWriter,
	rawWidth int,
) error {
	for i := 0; i < len(c.columns); {
		if c.columns[i].visible {
			i++

			continue
		}

		first := i
		for i < len(c.columns) && !c.columns[i].visible {
			i++
		}

		if err := stream.SetColVisible(
			rawWidth+first+1,
			rawWidth+i,
			false,
		); err != nil {
			return err
		}
	}

	return nil
}

func (c *chartColumns) appendRow(
	row []any,
	index int,
	loc *time.Location,
) []any {
	for _, col := range c.columns {
		var value any

		if index < len(col.values) {
			value = dataCellValue(col.values[index], loc)
		}

		row = append(row, value)
	}

	return row
}

func nativeChartsBySource(
	definition layout.Layout,
	charts []nativeChart,
) map[string][]*nativeChart {
	sources := make(map[string]string)
	add := func(rows []layout.Row) {
		for _, row := range rows {
			for _, block := range row.Blocks {
				if block.Type == layout.BlockTypeChart {
					sources[block.ID] = block.Table
				}
			}
		}
	}

	if len(definition.Tabs) == 0 {
		add(definition.Rows)
	} else {
		for _, tab := range definition.Tabs {
			add(tab.Rows)
		}
	}

	groups := make(map[string][]*nativeChart)
	for i := range charts {
		name := sources[charts[i].block.ID]

		groups[name] = append(groups[name], &charts[i])
	}

	return groups
}

func prepareChartColumns(
	sheet string,
	rawWidth int,
	charts []*nativeChart,
) (chartColumns, error) {
	var data chartColumns

	sheetRef := "'" + strings.ReplaceAll(sheet, "'", "''") + "'!"

	for _, chart := range charts {
		view := chart.block.Chart
		domain := chartDomain(view)
		extent := bubbleExtent(view)

		chart.series = make([]excelize.ChartSeries, len(view.Series))

		for i, series := range view.Series {
			categories, values, sizes := projectChartSeries(
				view,
				series,
				domain,
			)

			first, err := excelize.ColumnNumberToName(
				rawWidth + len(data.columns) + 1,
			)
			if err != nil {
				return chartColumns{}, err
			}

			second, err := excelize.ColumnNumberToName(
				rawWidth + len(data.columns) + 2,
			)
			if err != nil {
				return chartColumns{}, err
			}

			record := &chart.series[i]

			record.Name = sheetRef + "$" + second + "$1"
			record.Categories = chartRef(sheetRef, first, len(categories))
			record.Values = chartRef(sheetRef, second, len(values))
			data.rows = max(data.rows, len(values))
			data.columns = append(
				data.columns,
				chartColumn{heading: chart.block.ID, values: categories},
				chartColumn{heading: series.Title, values: values},
			)

			if view.Kind == layout.ChartKindBubble {
				for i, value := range sizes {
					diameter := 4.0
					if extent > 0 {
						diameter += 30 * math.Sqrt(
							max(0, chartNumeric(value)/extent),
						)
					}

					sizes[i] = diameter * diameter
				}

				third, err := excelize.ColumnNumberToName(
					rawWidth + len(data.columns) + 1,
				)
				if err != nil {
					return chartColumns{}, err
				}

				record.Sizes = chartRef(sheetRef, third, len(sizes))
				data.columns = append(
					data.columns,
					chartColumn{heading: "Размер", values: sizes},
				)
			}
		}

		if isXYChart(view.Kind) && view.XType != chartTime {
			data.addAxisLabels(chart.block)
		}
	}

	if rawWidth+len(data.columns) > excelize.MaxColumns {
		return chartColumns{}, excelize.ErrColumnNumber
	}

	for _, column := range data.columns {
		if err := validateCellText(column.heading); err != nil {
			return chartColumns{}, err
		}

		for _, value := range column.values {
			if err := validateCellText(value); err != nil {
				return chartColumns{}, err
			}
		}
	}

	return data, nil
}

func (c *chartColumns) addAxisLabels(block document.Block) {
	view := block.Chart
	indices := xyCategoryIndices(view.Categories)
	numbers := make([]any, len(indices))
	labels := make([]any, len(indices))

	for _, label := range view.Categories {
		index := indices[table.ValueKey(label)]
		if numbers[index-1] == nil {
			numbers[index-1] = index
			labels[index-1] = format.FormatValue(
				label,
				view.Formats.X,
				view.Location,
			)
		}
	}

	c.rows = max(c.rows, len(labels))
	c.columns = append(
		c.columns,
		chartColumn{
			heading: block.ID + " — номер X",
			values:  numbers,
			visible: true,
		},
		chartColumn{
			heading: block.ID + " — подпись X",
			values:  labels,
			visible: true,
		},
	)
}

func chartRef(sheet, col string, size int) string {
	return sheet + "$" + col + "$2:$" + col + "$" + strconv.Itoa(max(2, size+1))
}

func isXYChart(kind layout.ChartKind) bool {
	return kind == layout.ChartKindScatter || kind == layout.ChartKindBubble
}

func isSliceChart(kind layout.ChartKind) bool {
	return kind == layout.ChartKindPie || kind == layout.ChartKindDoughnut
}

func chartDomain(chart *document.ChartView) []any {
	if isXYChart(chart.Kind) || isSliceChart(chart.Kind) ||
		chart.Kind == layout.ChartKindRadar {
		return nil
	}

	occurrences := make(map[any]int)
	for _, series := range chart.Series {
		local := make(map[any]int)
		for _, point := range series.Points {
			key := table.ValueKey(point.X)
			local[key]++

			occurrences[key] = max(occurrences[key], local[key])
		}
	}

	order := chart.Categories
	if chart.XType == chartTime {
		order = append([]any(nil), order...)
		slices.SortStableFunc(order, func(left, right any) int {
			a, leftTime := left.(time.Time)
			b, rightTime := right.(time.Time)

			if leftTime != rightTime {
				if leftTime {
					return -1
				}

				return 1
			}

			return a.Compare(b)
		})
	}

	var domain []any

	for _, category := range order {
		if chart.XType == chartTime && category == nil {
			continue
		}

		key := table.ValueKey(category)
		for range occurrences[key] {
			domain = append(domain, category)
		}

		delete(occurrences, key)
	}

	return domain
}

func projectChartSeries(
	chart *document.ChartView,
	series document.Series,
	domain []any,
) (categories, values, sizes []any) {
	switch {
	case isXYChart(chart.Kind):
		return xySeries(chart, series)
	case isSliceChart(chart.Kind), chart.Kind == layout.ChartKindRadar:
		for _, point := range series.Points {
			categories = append(
				categories,
				format.FormatValue(
					point.Label,
					chart.Formats.Label,
					chart.Location,
				),
			)
			if isSliceChart(chart.Kind) {
				values = append(values, point.Value)
			} else {
				values = append(values, point.Y)
			}
		}

	default:
		points := make(map[any][]any)
		for _, point := range series.Points {
			key := table.ValueKey(point.X)

			points[key] = append(points[key], point.Y)
		}

		for _, x := range domain {
			category := x
			if chart.XType != chartTime {
				category = format.FormatValue(
					x,
					chart.Formats.X,
					chart.Location,
				)
			}

			categories = append(categories, category)

			key := table.ValueKey(x)

			var value any

			if valuesAtX := points[key]; len(valuesAtX) != 0 {
				value, points[key] = valuesAtX[0], valuesAtX[1:]
			}

			values = append(values, value)
		}
	}

	return categories, values, nil
}

func xySeries(
	chart *document.ChartView,
	series document.Series,
) (x, y, sizes []any) {
	var categoryNumbers map[any]int

	if chart.XType != chartTime {
		categoryNumbers = xyCategoryIndices(chart.Categories)
	}

	for _, point := range series.Points {
		var coordinate any

		if chart.XType == chartTime {
			timestamp, ok := point.X.(time.Time)
			if !ok {
				continue
			}

			coordinate = timestamp
		} else {
			coordinate = categoryNumbers[table.ValueKey(point.X)]
		}

		if chart.Kind == layout.ChartKindBubble {
			sizes = append(sizes, point.Size)
		}

		x = append(x, coordinate)
		y = append(y, point.Y)
	}

	return x, y, sizes
}

func xyCategoryIndices(categories []any) map[any]int {
	indices := make(map[any]int, len(categories))
	for _, category := range categories {
		key := table.ValueKey(category)
		if _, exists := indices[key]; !exists {
			indices[key] = len(indices) + 1
		}
	}

	return indices
}

func bubbleExtent(chart *document.ChartView) float64 {
	var extent float64

	if chart.Kind == layout.ChartKindBubble {
		for _, series := range chart.Series {
			for _, point := range series.Points {
				extent = max(extent, chartNumeric(point.Size))
			}
		}
	}

	return extent
}

func chartNumeric(value any) float64 {
	switch n := table.ValueKey(value).(type) {
	case int64:
		return float64(n)
	case float64:
		return n
	default:
		return 0
	}
}

func seriesFormat(chart *document.ChartView, row document.Series) format.Spec {
	if row.Format.Kind != "" {
		return row.Format
	}

	return cmp.Or(chart.Formats.Y, chart.Formats.Value)
}

func missingChartData(block document.Block) error {
	return fmt.Errorf("xlsx chart %q has no matching data sheet", block.ID)
}
