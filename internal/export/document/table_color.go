package document

import (
	"context"
	"fmt"
	"math"
	"reflect"

	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/lucasb-eyer/go-colorful"
)

type numberRange struct {
	min, max float64
	set      bool
}

type tableColorScale struct {
	numberRange

	stops []colorful.Color
}

type miniBarStyle struct {
	enabled bool
	extent  float64
}

func prepareColorScale(
	ctx context.Context,
	position int,
	scale layout.ColorScale,
	source []table.Column,
	rows [][]any,
	index map[string]int,
) (*tableColorScale, error) {
	field, found := index[scale.Field]
	if !found || !numericTableColumn(source[field].Type) {
		return nil, withBlockPath(
			blockFailure(
				"Цветовая шкала требует числовую колонку из входной таблицы.",
			),
			fmt.Sprintf("/conditional/%d/scale/field", position),
		)
	}

	if len(scale.Stops) < 2 || len(scale.Stops) > 3 {
		return nil, blockFailure("Цветовая шкала требует два или три цвета.")
	}

	limits, err := tableNumberRange(ctx, rows, field)
	if err != nil {
		return nil, err
	}

	limits, err = scaleLimits(limits, scale.Min, scale.Max)
	if err != nil {
		return nil, withBlockPath(
			err,
			fmt.Sprintf("/conditional/%d/scale/min", position),
		)
	}

	stops := make([]colorful.Color, 0, len(scale.Stops))
	for _, name := range scale.Stops {
		hex, err := resolvePaletteColor(name)
		if err != nil {
			return nil, err
		}

		color, err := colorful.Hex(hex)
		if err != nil {
			return nil, blockFailure("Не удалось применить цвет шкалы.")
		}

		stops = append(stops, color)
	}

	return &tableColorScale{numberRange: limits, stops: stops}, nil
}

func scaleLimits(
	limits numberRange,
	lower, upper *float64,
) (numberRange, error) {
	if lower != nil && upper != nil && *lower > *upper {
		return numberRange{}, blockFailure(
			"Нижняя граница шкалы превышает верхнюю.",
		)
	}

	if lower != nil {
		if !finite(*lower) {
			return numberRange{}, blockFailure(
				"Граница цветовой шкалы должна быть конечной.",
			)
		}

		limits.min = *lower
		if upper == nil && (!limits.set || limits.max < limits.min) {
			limits.max = limits.min
		}
	}

	if upper != nil {
		if !finite(*upper) {
			return numberRange{}, blockFailure(
				"Граница цветовой шкалы должна быть конечной.",
			)
		}

		limits.max = *upper
		if lower == nil && (!limits.set || limits.min > limits.max) {
			limits.min = limits.max
		}
	}

	return limits, nil
}

func (scale tableColorScale) color(value float64) string {
	position := scale.position(value)

	if len(scale.stops) == 2 {
		return blendColors(scale.stops[0], scale.stops[1], position)
	}

	if position <= 0.5 {
		return blendColors(scale.stops[0], scale.stops[1], position*2)
	}

	return blendColors(scale.stops[1], scale.stops[2], position*2-1)
}

func (scale tableColorScale) position(value float64) float64 {
	switch {
	case value < scale.min:
		return 0
	case value > scale.max:
		return 1
	case scale.min == scale.max:
		return 0.5
	default:
		width := scale.max - scale.min
		if math.IsInf(width, 1) {
			// Половины сохраняют пропорцию на диапазоне между предельными float64.
			return (value/2 - scale.min/2) / (scale.max/2 - scale.min/2)
		}

		return (value - scale.min) / width
	}
}

func blendColors(from, to colorful.Color, position float64) string {
	return from.BlendOkLab(to, position).Clamped().Hex()
}

func prepareMiniBars(
	ctx context.Context,
	view *TableView,
	source []table.Column,
	rows [][]any,
	index map[string]int,
) ([]miniBarStyle, error) {
	var bars []miniBarStyle

	for i, column := range view.Columns {
		if column.Bar == nil {
			continue
		}

		field := index[column.Field]
		if !numericTableColumn(source[field].Type) {
			return nil, blockFailure("Мини-бар требует числовую колонку.")
		}

		limits, err := tableNumberRange(ctx, rows, field)
		if err != nil {
			return nil, err
		}

		hex, err := resolvePaletteColor(column.Bar.Color)
		if err != nil {
			return nil, err
		}

		if hex == "" {
			hex = layout.Palette[0].Hex
		}

		if bars == nil {
			bars = make([]miniBarStyle, len(view.Columns))
			view.BarColors = make([]string, len(view.Columns))
		}

		bars[i] = miniBarStyle{
			enabled: true,
			extent:  max(math.Abs(limits.min), math.Abs(limits.max)),
		}
		view.BarColors[i] = hex
	}

	return bars, nil
}

func (style miniBarStyle) ratio(value any) *float64 {
	if !style.enabled || value == nil {
		return nil
	}

	var ratio float64

	if style.extent > 0 {
		ratio = numericTableValue(value) / style.extent
	}

	return &ratio
}

func tableNumberRange(
	ctx context.Context,
	rows [][]any,
	field int,
) (numberRange, error) {
	var limits numberRange

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return numberRange{}, err
		}

		if row[field] == nil {
			continue
		}

		value := numericTableValue(row[field])
		if !limits.set {
			limits = numberRange{min: value, max: value, set: true}

			continue
		}

		limits.min = min(limits.min, value)
		limits.max = max(limits.max, value)
	}

	return limits, nil
}

func numericTableValue(value any) float64 {
	switch value.(type) {
	case float32, float64:
		return reflect.ValueOf(value).Float()
	default:
		return float64(reflect.ValueOf(value).Int())
	}
}

func resolvePaletteColor(name string) (string, error) {
	if name == "" {
		return "", nil
	}

	for _, color := range layout.Palette {
		if color.Name == name {
			return color.Hex, nil
		}
	}

	return "", blockFailure("Неизвестный цвет палитры.")
}
