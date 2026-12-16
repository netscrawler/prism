package html

import (
	"maps"
	"slices"
	"sort"
	"strconv"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
)

func slicesChart(chart *document.ChartView, opt option) {
	series := chart.Series[0]
	data := make([]option, 0, len(series.Points))

	for _, point := range series.Points {
		item := option{
			nameField: format.FormatValue(
				point.Label,
				chart.Formats.Label,
				chart.Location,
			),
			valueField: point.Value,
		}
		if chart.Clickable {
			item[rowIndexField] = point.RowIndex
		}

		data = append(data, item)
	}

	item := option{
		nameField:   series.Title,
		dataField:   data,
		formatField: chartFormat(chart.Formats.Value),
	}
	if chart.Kind == layout.ChartKindFunnel {
		item[typeField] = "funnel"
		item["sort"] = "none"

		maps.Copy(item, chartInsets(chart.Legend))
	} else {
		item[typeField] = "pie"
		item[centerField] = chartCenter(chart.Legend)
		item["radius"] = "60%"

		if chart.Kind == layout.ChartKindDoughnut {
			item["radius"] = []string{"35%", "60%"}
		}
	}

	opt[seriesField] = []option{item}
}

type treemapNode struct {
	Name     string         `json:"name"`
	Value    any            `json:"value,omitempty"`
	Children []*treemapNode `json:"children,omitempty"`
	RowIndex *int           `json:"row_index,omitempty"`
}

func treemap(chart *document.ChartView, opt option) {
	series := chart.Series[0]
	item := chartInsets(chart.Legend)

	item[typeField], item[nameField] = "treemap", series.Title
	item["roam"], item["nodeClick"] = false, false
	item["breadcrumb"] = option{showField: false}
	item[dataField] = treemapNodes(series.Points, chart)
	item[formatField] = chartFormat(chart.Formats.Value)
	opt[seriesField] = []option{item}
}

func treemapNodes(
	points []document.ChartPoint,
	chart *document.ChartView,
) []*treemapNode {
	parents := make(map[any]*treemapNode)

	var orderedParents []*treemapNode

	for _, point := range points {
		if point.Parent == nil {
			continue
		}

		key := table.ValueKey(point.Parent)
		if parents[key] == nil {
			node := &treemapNode{
				Name: format.FormatValue(
					point.Parent,
					chart.Formats.Parent,
					chart.Location,
				),
			}

			parents[key] = node
			orderedParents = append(orderedParents, node)
		}
	}

	roots := make([]*treemapNode, 0, len(points))
	placed := make(map[*treemapNode]bool)

	for _, point := range points {
		node := parents[table.ValueKey(point.Label)]
		if node == nil {
			node = &treemapNode{}
		}

		node.Name = format.FormatValue(
			point.Label,
			chart.Formats.Label,
			chart.Location,
		)
		node.Value = point.Value

		if chart.Clickable {
			node.RowIndex = new(point.RowIndex)
		}

		placed[node] = true

		if point.Parent == nil {
			roots = append(roots, node)
		} else {
			parent := parents[table.ValueKey(point.Parent)]

			parent.Children = append(parent.Children, node)
		}
	}

	for _, parent := range orderedParents {
		if !placed[parent] {
			roots = append(roots, parent)
		}
	}

	return roots
}

func gauge(chart *document.ChartView, opt option) {
	view := chart.Gauge

	// ECharts ожидает накопленные доли шкалы вместо исходных порогов.
	thresholds := slices.Clone(view.Thresholds)
	sort.SliceStable(
		thresholds,
		func(i, j int) bool { return thresholds[i].To < thresholds[j].To },
	)

	colors := make([][]any, 0, len(thresholds)+1)
	for _, threshold := range thresholds {
		if fraction := (threshold.To - view.Min) / (view.Max - view.Min); fraction > 0 {
			colors = append(colors, []any{min(1.0, fraction), threshold.Color})
			if fraction >= 1 {
				break
			}
		}
	}

	if len(colors) == 0 || colors[len(colors)-1][0] != 1.0 {
		colors = append(colors, []any{1.0, thresholds[len(thresholds)-1].Color})
	}

	data := option{valueField: view.Value}
	if chart.Clickable {
		data[rowIndexField] = 0
	}

	opt[seriesField] = []option{
		{
			typeField:   "gauge",
			nameField:   view.Title,
			minField:    view.Min,
			maxField:    view.Max,
			centerField: chartCenter(chart.Legend),
			"radius":    "78%",
			"axisLine":  option{"lineStyle": option{colorField: colors}},
			dataField:   []option{data},
			formatField: chartFormat(view.Format),
		},
	}
}

func radar(chart *document.ChartView, opt option) {
	indicators := make([]option, len(chart.Categories))
	for i, label := range chart.Categories {
		var low, high float64

		for _, row := range chart.Series {
			if value := row.Points[i].Y; value != nil {
				numeric := chartNumber(value)

				low, high = min(low, numeric), max(high, numeric)
			}
		}

		if low == high {
			high = 1
		}

		indicators[i] = option{
			nameField: format.FormatValue(
				label,
				chart.Formats.Label,
				chart.Location,
			),
			minField: low,
			maxField: high,
		}
	}

	series := make([]option, 0, len(chart.Series))
	for _, row := range chart.Series {
		values := make([]any, len(row.Points))
		for i, point := range row.Points {
			values[i] = point.Y
		}

		item := plottedSeries(
			"radar",
			row,
			[]option{{nameField: row.Title, valueField: values}},
			chartFormat(row.Format),
		)
		if chart.Clickable {
			indices := make([]int, len(row.Points))
			for i, point := range row.Points {
				indices[i] = point.RowIndex
			}

			item[rowIndicesField] = indices
		}

		series = append(series, item)
	}

	opt["radar"] = option{
		"indicator": indicators,
		centerField: chartCenter(chart.Legend),
		"radius":    "56%",
	}
	opt[seriesField] = series
}

func sankey(chart *document.ChartView, opt option) {
	series := chart.Series[0]
	nodes := make([]option, 0)
	index := make(map[any]string)
	addNode := func(value any, spec format.Spec) string {
		key := table.ValueKey(value)
		if id, exists := index[key]; exists {
			return id
		}

		id := strconv.Itoa(len(nodes))
		color := layout.Palette[len(nodes)%len(layout.Palette)].Hex

		index[key] = id
		nodes = append(nodes, option{
			"id":      id,
			nameField: format.FormatValue(value, spec, chart.Location),
			itemStyle: option{colorField: color},
		})

		return id
	}

	links := make([]option, 0, len(series.Points))
	for _, point := range series.Points {
		if point.Value != nil {
			edge := option{
				"source": addNode(point.Source, chart.Formats.Source),
				"target": addNode(point.Target, chart.Formats.Target),
				"source_name": format.FormatValue(
					point.Source,
					chart.Formats.Source,
					chart.Location,
				),
				"target_name": format.FormatValue(
					point.Target,
					chart.Formats.Target,
					chart.Location,
				),
				valueField: point.Value,
			}
			if chart.Clickable {
				edge[rowIndexField] = point.RowIndex
			}

			links = append(links, edge)
		}
	}

	item := chartInsets(chart.Legend)

	item[typeField], item[nameField], item[dataField], item["links"] = "sankey", series.Title, nodes, links
	item["draggable"] = false
	item["lineStyle"] = option{colorField: "gradient"}
	item[formatField] = chartFormat(chart.Formats.Value)
	opt[seriesField] = []option{item}
}
