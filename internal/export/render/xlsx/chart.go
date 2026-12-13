package xlsx

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"

	"github.com/xuri/excelize/v2"
)

const (
	chartTime  = "time"
	rightSide  = "right"
	topSide    = "top"
	bottomSide = "bottom"
)

type nativeChart struct {
	block  document.Block
	sheet  string
	row    int
	span   columnSpan
	grid   int
	series []excelize.ChartSeries
}

func chartPlacement(
	row int,
	span columnSpan,
	grid int,
	height string,
) (string, excelize.ChartDimension, error) {
	// Match excelize's drawing units for the report's uniform columns and default rows.
	colPixels := uint(math.Round(reportGridColumnWidth(grid) * 8))
	// Excelize rounds the worksheet's default 15 pt rows to 18 pixels.
	const rowPixels = 18

	cell, err := excelize.CoordinatesToCellName(span.first, row)

	return cell, excelize.ChartDimension{
		Width:  colPixels * uint(span.width),
		Height: rowPixels * uint(chartRows(height)),
	}, err
}

func writeNativeCharts(
	ctx context.Context,
	book *excelize.File,
	charts []nativeChart,
) error {
	for i, chart := range charts {
		if err := ctx.Err(); err != nil {
			return err
		}

		if chart.series == nil ||
			len(chart.series) != len(chart.block.Chart.Series) {
			return missingChartData(chart.block)
		}

		if err := chart.write(book, i+1); err != nil {
			return fmt.Errorf("write xlsx chart %q: %w", chart.block.ID, err)
		}
	}

	return nil
}

func (c nativeChart) write(book *excelize.File, index int) error {
	view := c.block.Chart

	anchor, size, err := chartPlacement(c.row, c.span, c.grid, view.Height)
	if err != nil {
		return err
	}

	plots, order, onlySecondary := c.plots()
	for _, plot := range plots {
		plot.Dimension = size
	}

	first := plots[0]

	first.Legend = excelize.ChartLegend{
		Position: chartLegendPosition(view.Legend),
		Font:     &excelize.Font{Family: bookFont},
	}

	if c.block.Title != "" {
		first.Title = excelize.ChartTitle{
			Paragraph: []excelize.RichTextRun{
				{Text: c.block.Title, Font: &excelize.Font{Family: bookFont}},
			},
		}
	}

	if err := book.AddChart(c.sheet, anchor, first, plots[1:]...); err != nil {
		return err
	}

	return finalizeChartXML(
		book,
		"xl/charts/chart"+strconv.Itoa(index)+".xml",
		view,
		order,
		onlySecondary,
	)
}

func (c nativeChart) plots() ([]*excelize.Chart, []int, bool) {
	view := c.block.Chart

	var (
		plots []*excelize.Chart
		order []int
	)

	primary := false

	for _, series := range view.Series {
		if series.Axis != rightSide {
			primary = true
		}
	}

	onlyRight := view.Kind == layout.ChartKindCombo && !primary &&
		len(view.Series) != 0

	if len(view.Series) == 0 {
		return []*excelize.Chart{
			configuredChart(
				view,
				nativeChartType(view, document.Series{}),
				format.Spec{},
				false,
			),
		}, nil, false
	}

	for _, right := range []bool{false, true} {
		axisSpec := format.Spec{}
		byKey := make(map[excelize.ChartType]int)
		grouped := make([][]int, 0)
		first := len(plots)

		for i, s := range view.Series {
			if (view.Kind == layout.ChartKindCombo && s.Axis == rightSide) != right {
				continue
			}

			if axisSpec.Kind == "" {
				axisSpec = seriesFormat(view, s)
			}

			key := nativeChartType(view, s)
			at, found := byKey[key]

			if !found {
				at = len(plots)
				byKey[key] = at
				plots = append(
					plots,
					configuredChart(
						view,
						key,
						axisSpec,
						right && !onlyRight,
					),
				)
				grouped = append(grouped, nil)
			}

			series := c.series[i]
			styleChartSeries(view, s, &series)

			plots[at].Series = append(plots[at].Series, series)
			grouped[at-first] = append(grouped[at-first], i)
		}

		for _, indices := range grouped {
			order = append(order, indices...)
		}
	}

	return plots, order, onlyRight
}

func configuredChart(
	view *document.ChartView,
	kind excelize.ChartType,
	y format.Spec,
	secondary bool,
) *excelize.Chart {
	x := view.Formats.X
	if view.Kind == layout.ChartKindRadar {
		x = view.Formats.Label
	}

	chart := &excelize.Chart{
		Type:         kind,
		VaryColors:   new(false),
		ShowBlanksAs: "gap",
		XAxis: excelize.ChartAxis{
			NumFmt: chartNumFmt(x),
			Font:   excelize.Font{Family: bookFont},
		},
		YAxis: excelize.ChartAxis{
			NumFmt:    chartNumFmt(y),
			Font:      excelize.Font{Family: bookFont},
			Secondary: secondary,
		},
		PlotArea: excelize.ChartPlotArea{NumFmt: chartNumFmt(y)},
		HoleSize: 58,
	}
	if isXYChart(view.Kind) && view.XType != chartTime {
		chart.XAxis.NumFmt = chartNumFmt(format.Spec{Kind: format.Integer})
		chart.XAxis.Minimum = new(1.0)
		chart.XAxis.Maximum = new(
			float64(max(2, len(xyCategoryIndices(view.Categories)))),
		)
	}

	return chart
}

func chartNumFmt(spec format.Spec) excelize.ChartNumFmt {
	if spec.Kind == "" {
		return excelize.ChartNumFmt{}
	}

	return excelize.ChartNumFmt{CustomNumFmt: format.ExcelNumFmt(spec)}
}

func styleChartSeries(
	view *document.ChartView,
	s document.Series,
	series *excelize.ChartSeries,
) {
	series.Fill = chartFill(s.Color)
	series.Marker = excelize.ChartMarker{Fill: series.Fill, Symbol: "circle"}

	if isSliceChart(view.Kind) {
		series.DataPoint = make([]excelize.ChartDataPoint, len(s.Points))
		for i := range s.Points {
			color := layout.Palette[i%len(layout.Palette)].Hex

			series.DataPoint[i] = excelize.ChartDataPoint{
				Index: i,
				Fill:  chartFill(color),
			}
		}
	}
}

func chartFill(color string) excelize.Fill {
	return excelize.Fill{
		Type:    "pattern",
		Pattern: 1,
		Color:   []string{hexColor(color)},
	}
}

func nativeChartType(
	view *document.ChartView,
	s document.Series,
) excelize.ChartType {
	switch view.Kind {
	case layout.ChartKindLine:
		return excelize.Line
	case layout.ChartKindArea:
		if view.Stacked {
			return excelize.AreaStacked
		}

		return excelize.Area

	case layout.ChartKindBar:
		if view.Horizontal {
			if view.Stacked {
				return excelize.BarStacked
			}

			return excelize.Bar
		}

		if view.Stacked {
			return excelize.ColStacked
		}

		return excelize.Col

	case layout.ChartKindCombo:
		if s.As == "line" {
			return excelize.Line
		}

		return excelize.Col

	case layout.ChartKindScatter:
		return excelize.Scatter
	case layout.ChartKindBubble:
		return excelize.Bubble
	case layout.ChartKindPie:
		return excelize.Pie
	case layout.ChartKindDoughnut:
		return excelize.Doughnut
	case layout.ChartKindRadar:
		return excelize.Radar
	default:
		return excelize.Line
	}
}

func chartLegendPosition(value string) string {
	switch value {
	case topSide, bottomSide:
		return value
	case rightSide:
		return value
	default:
		return "none"
	}
}
