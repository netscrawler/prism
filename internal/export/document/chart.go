package document

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

const (
	axisTime        = "time"
	maxChartSeries  = 20
	maxChartPoints  = 5000
	maxTreemapDepth = 256
)

type chartInput struct {
	source    table.Table
	index     map[string]int
	loc       *time.Location
	formats   map[string]format.Spec
	clickable bool
}

type chartField struct {
	path    string
	name    string
	index   int
	numeric bool
	spec    format.Spec
}

func categoryField(
	name, path string,
) *chartField {
	return &chartField{name: name, path: path}
}

func measureField(name, path string) *chartField {
	return &chartField{name: name, numeric: true, path: path}
}

func (field *chartField) value(row []any) any {
	if field == nil {
		return nil
	}

	return row[field.index]
}

func (field *chartField) resolvedFormat() format.Spec {
	if field == nil {
		return format.Spec{}
	}

	return field.spec
}

func (input chartInput) bind(fields ...*chartField) error {
	for _, field := range fields {
		if field == nil {
			continue
		}

		index, ok := input.index[field.name]
		if !ok || field.name == "" {
			return withBlockPath(
				blockFailure("Колонка графика отсутствует во входной таблице."),
				field.path,
			)
		}

		kind := input.source.Columns[index].Type
		if field.numeric && !numericTableColumn(kind) {
			return withBlockPath(
				blockFailure("График требует числовую колонку."),
				field.path,
			)
		}

		spec, _, err := prepareCellFormat(input.formats[field.name], kind)
		if err != nil {
			return withBlockPath(err, field.path)
		}

		field.index = index
		field.spec = spec
	}

	return nil
}

func (input chartInput) axisType(field *chartField) string {
	switch input.source.Columns[field.index].Type {
	case table.Date, table.DateTime:
		return axisTime
	default:
		return "category"
	}
}

func resolveChart(
	ctx context.Context,
	source table.Table,
	block layout.Block,
	loc *time.Location,
) (*ChartView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	options := block.ChartOptions
	series := len(options.Series)

	if series > maxChartSeries ||
		len(source.Rows) > maxChartPoints/max(1, series) {
		return nil, chartLimit()
	}

	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, err
	}

	input := chartInput{
		source:    source,
		index:     index,
		loc:       loc,
		formats:   options.Formats,
		clickable: block.OnClick != nil,
	}
	view := &ChartView{
		Kind: options.Kind, Legend: options.Legend, Height: options.Height,
		Stacked: options.Stacked, Horizontal: options.Horizontal, Location: loc,
	}

	switch options.Kind {
	case layout.ChartKindGauge:
		view.Gauge, err = input.gauge(ctx, options)
	case layout.ChartKindRadar:
		err = input.wide(ctx, view, block.Label, options.Series)
	case layout.ChartKindCombo:
		err = input.wide(ctx, view, options.X, options.Series)
	case layout.ChartKindLine, layout.ChartKindArea, layout.ChartKindBar:
		if len(options.Series) != 0 {
			err = input.wide(ctx, view, options.X, options.Series)
		} else {
			err = input.points(ctx, view, chartProjection{
				x: categoryField(
					options.X,
					"/x",
				),
				y:     measureField(options.Value, "/value"),
				split: categoryField(options.SplitBy, "/split_by"),
			})
		}

	default:
		err = input.otherPoints(ctx, view, options, block.Label)
	}

	if err != nil {
		return nil, err
	}

	return view, nil
}

func chartLimit() BlockError {
	return BlockError{
		Code:    ChartTooLarge,
		Message: "Превышен лимит числа рядов или точек графика.",
	}
}

func chartColor(name string, position int) (string, error) {
	if name == "" {
		return layout.Palette[position%len(layout.Palette)].Hex, nil
	}

	return resolvePaletteColor(name)
}

func (input chartInput) wide(
	ctx context.Context,
	view *ChartView,
	category string,
	series []layout.Series,
) error {
	if len(series) == 0 {
		return blockFailure("Не заданы ряды данных графика.")
	}

	radar := view.Kind == layout.ChartKindRadar
	axis := categoryField(category, "/x")

	if radar {
		axis.path = "/label"
	}

	if err := input.bind(axis); err != nil {
		return err
	}

	if radar {
		view.Formats.Label = axis.spec
	} else {
		view.XType = input.axisType(axis)
		view.Formats.X = axis.spec
	}

	fields := make([]*chartField, len(series))

	view.Series = make([]Series, len(series))

	for i, spec := range series {
		if view.Kind == layout.ChartKindCombo &&
			((spec.As != "bar" && spec.As != "line") ||
				(spec.Axis != "left" && spec.Axis != "right")) {
			return blockFailure(
				"У ряда комбинированного графика неверный вид или ось.",
			)
		}

		field := measureField(spec.Field, fmt.Sprintf("/series/%d/field", i))
		if err := input.bind(field); err != nil {
			return err
		}

		fields[i] = field

		color, err := chartColor(spec.Color, i)
		if err != nil {
			return err
		}

		view.Series[i] = Series{
			Title: cmp.Or(
				spec.Title,
				spec.Field,
			),
			Color:  color,
			As:     spec.As,
			Axis:   spec.Axis,
			Format: field.spec,
			Points: make([]ChartPoint, 0, len(input.source.Rows)),
		}
	}

	view.Categories = make([]any, 0, len(input.source.Rows))
	for rowIndex, row := range input.source.Rows {
		if err := ctx.Err(); err != nil {
			return err
		}

		category := axis.value(row)

		view.Categories = append(view.Categories, category)

		point := ChartPoint{X: category}
		if radar {
			point = ChartPoint{Label: category}
		}

		if input.clickable {
			point.RowIndex = rowIndex
		}

		for i, field := range fields {
			point.Y = field.value(row)

			series := &view.Series[i]

			series.Points = append(series.Points, point)
		}
	}

	return nil
}

type chartProjection struct {
	x      *chartField
	y      *chartField
	size   *chartField
	value  *chartField
	label  *chartField
	parent *chartField
	source *chartField
	target *chartField
	split  *chartField
}

func (input chartInput) otherPoints(
	ctx context.Context,
	view *ChartView,
	options layout.ChartOptions,
	label string,
) error {
	var projection chartProjection

	switch options.Kind {
	case layout.ChartKindScatter, layout.ChartKindBubble:
		projection.x = categoryField(options.X, "/x")
		projection.y = measureField(options.Y, "/y")

		if options.Kind == layout.ChartKindBubble {
			projection.size = measureField(options.Size, "/size")
		}

		if options.SplitBy != "" {
			projection.split = categoryField(options.SplitBy, "/split_by")
		}

	case layout.ChartKindPie, layout.ChartKindDoughnut,
		layout.ChartKindFunnel, layout.ChartKindTreemap:
		projection.label = categoryField(label, "/label")
		projection.value = measureField(options.Value, "/value")

		if options.Kind == layout.ChartKindTreemap && options.Parent != "" {
			projection.parent = categoryField(options.Parent, "/parent")
		}

	case layout.ChartKindHeatmap:
		projection.x = categoryField(options.X, "/x")
		projection.y = categoryField(options.Y, "/y")
		projection.value = measureField(options.Value, "/value")

	case layout.ChartKindSankey:
		projection.source = categoryField(options.Source, "/source")
		projection.target = categoryField(options.Target, "/target")
		projection.value = measureField(options.Value, "/value")

	default:
		return blockFailure("Неизвестный вид графика.")
	}

	if err := input.points(ctx, view, projection); err != nil {
		return err
	}

	switch options.Kind {
	case layout.ChartKindTreemap, layout.ChartKindSankey:
		return checkChartHierarchy(view.Series[0].Points, options.Kind)
	default:
		return nil
	}
}

func (input chartInput) points(
	ctx context.Context,
	view *ChartView,
	p chartProjection,
) error {
	if err := input.bind(
		p.x,
		p.y,
		p.size,
		p.value,
		p.label,
		p.parent,
		p.source,
		p.target,
		p.split,
	); err != nil {
		return err
	}

	if p.x != nil {
		view.XType = input.axisType(p.x)
	}

	view.Formats = ChartFormats{
		X: p.x.resolvedFormat(), Y: p.y.resolvedFormat(),
		Size: p.size.resolvedFormat(), Value: p.value.resolvedFormat(),
		Label: p.label.resolvedFormat(), Parent: p.parent.resolvedFormat(),
		Source: p.source.resolvedFormat(), Target: p.target.resolvedFormat(),
	}

	series := make(map[any]int)
	if p.split == nil {
		title := ""
		if field := cmp.Or(p.value, p.y); field != nil {
			title = field.name
		}

		view.Series = []Series{{
			Title:  title,
			Color:  layout.Palette[0].Hex,
			Points: make([]ChartPoint, 0, len(input.source.Rows)),
		}}
		series[nil] = 0
	}

	categories := make(map[any]struct{})
	for rowIndex, row := range input.source.Rows {
		if err := ctx.Err(); err != nil {
			return err
		}

		group := p.split.value(row)
		key := table.ValueKey(group)
		position, exists := series[key]

		if !exists {
			position = len(view.Series)
			if position == maxChartSeries {
				return chartLimit()
			}

			color := layout.Palette[position%len(layout.Palette)].Hex

			series[key] = position

			view.Series = append(
				view.Series,
				Series{
					Title: format.FormatValue(group, p.split.spec, input.loc),
					Color: color,
				},
			)
		}

		x := p.x.value(row)
		if p.x != nil {
			key := table.ValueKey(x)
			if _, found := categories[key]; !found {
				categories[key] = struct{}{}

				view.Categories = append(view.Categories, x)
			}
		}

		selected := &view.Series[position]

		point := ChartPoint{
			X: x, Y: p.y.value(row), Size: p.size.value(row),
			Value: p.value.value(row), Label: p.label.value(row),
			Parent: p.parent.value(row), Source: p.source.value(row),
			Target: p.target.value(row),
		}
		if input.clickable {
			point.RowIndex = rowIndex
		}

		selected.Points = append(selected.Points, point)
	}

	return nil
}

func (input chartInput) gauge(
	ctx context.Context,
	options layout.ChartOptions,
) (*ChartGauge, error) {
	if len(input.source.Rows) != 1 {
		return nil, blockFailure(
			"Индикатор требует ровно одну строку во входной таблице.",
		)
	}

	value := measureField(options.Value, "/value")
	if err := input.bind(value); err != nil {
		return nil, err
	}

	raw := value.value(input.source.Rows[0])
	if raw == nil {
		return nil, blockFailure("У индикатора отсутствует числовое значение.")
	}

	if options.Min == nil || options.Max == nil ||
		!finite(
			*options.Min,
		) || !finite(*options.Max) || *options.Min >= *options.Max {
		return nil, blockFailure("У индикатора недопустимые границы диапазона.")
	}

	if len(options.Thresholds) == 0 {
		return nil, blockFailure("У индикатора отсутствуют диапазоны цветов.")
	}

	thresholds := make([]layout.Threshold, len(options.Thresholds))
	for i, threshold := range options.Thresholds {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		color, err := resolvePaletteColor(threshold.Color)
		if err != nil {
			return nil, err
		}

		if color == "" || !finite(threshold.To) {
			return nil, blockFailure("У индикатора недопустимая граница цвета.")
		}

		thresholds[i] = layout.Threshold{To: threshold.To, Color: color}
	}

	return &ChartGauge{
		Title:      value.name,
		Value:      raw,
		Min:        *options.Min,
		Max:        *options.Max,
		Thresholds: thresholds,
		Format:     value.spec,
	}, nil
}
