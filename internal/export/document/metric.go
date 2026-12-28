package document

import (
	"context"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

func resolveMetric(
	ctx context.Context,
	tables map[string]table.Table,
	source table.Table,
	block layout.Block,
	loc *time.Location,
) (*MetricView, error) {
	if len(source.Rows) != 1 {
		return nil, blockFailure(
			"Метрика требует ровно одну строку во входной таблице.",
		)
	}

	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, err
	}

	field, found := index[block.Field]
	if !found {
		return nil, withBlockPath(
			blockFailure("Колонка метрики отсутствует во входной таблице."),
			"/field",
		)
	}

	cell, err := metricCell(
		source.Rows[0][field],
		source.Columns[field].Type,
		block.Spec,
		loc,
	)
	if err != nil {
		return nil, err
	}

	view := &MetricView{Label: block.Label, Value: cell}
	if block.Compare != "" {
		compare, found := index[block.Compare]
		if !found {
			return nil, withBlockPath(
				blockFailure(
					"Колонка сравнения отсутствует во входной таблице.",
				),
				"/compare",
			)
		}

		view.Delta, err = resolveMetricDelta(
			source,
			field,
			compare,
			block.MetricOptions,
			loc,
		)
		if err != nil {
			return nil, err
		}
	}

	if block.Spark != nil {
		if block.Spark.Table == block.Table {
			return nil, blockFailure(
				"Мини-график требует отдельную входную таблицу.",
			)
		}

		view.Spark, err = resolveSpark(ctx, tables, *block.Spark)
		if err != nil {
			return nil, err
		}
	}

	return view, nil
}

func metricCell(
	value any,
	kind table.Type,
	spec format.Spec,
	loc *time.Location,
) (Cell, error) {
	spec, code, err := prepareCellFormat(spec, kind)
	if err != nil {
		return Cell{}, err
	}

	return Cell{
		Raw:    value,
		Text:   format.FormatValue(value, spec, loc),
		NumFmt: code,
	}, nil
}

func resolveMetricDelta(
	source table.Table,
	field, compare int,
	options layout.MetricOptions,
	loc *time.Location,
) (*MetricDelta, error) {
	current, base := source.Rows[0][field], source.Rows[0][compare]
	kind, baseKind := source.Columns[field].Type, source.Columns[compare].Type

	if current == nil || base == nil ||
		!numericTableColumn(kind) || !numericTableColumn(baseKind) {
		return nil, blockFailure(
			"Сравнение метрики требует два числовых значения.",
		)
	}

	baseline := decimalTableValue(base, baseKind)
	delta := decimalTableValue(current, kind).Sub(baseline)

	if baseKind == table.Number {
		kind = table.Number
	}

	value, err := numericDelta(delta, kind)
	if err != nil {
		return nil, err
	}

	absoluteSpec := options.Spec
	relativeSpec := format.Spec{Kind: format.Percent}

	if delta.IsPositive() {
		absoluteSpec.Prefix = "+" + absoluteSpec.Prefix
		relativeSpec.Prefix = "+"
	}

	absolute, err := metricCell(value, kind, absoluteSpec, loc)
	if err != nil {
		return nil, err
	}

	color, err := metricDeltaColor(delta.Sign(), options.Good)
	if err != nil {
		return nil, err
	}

	result := &MetricDelta{Absolute: absolute, Color: color}
	if !baseline.IsZero() {
		exact := delta.Rat()
		exact.Quo(exact, baseline.Abs().Rat())

		fraction, _ := exact.Float64()
		if !finite(fraction) {
			return nil, blockFailure(
				"Относительная дельта выходит за диапазон числа.",
			)
		}

		relative, err := metricCell(fraction, table.Number, relativeSpec, loc)
		if err != nil {
			return nil, err
		}

		result.Relative = &relative
	}

	return result, nil
}

func numericDelta(value decimal.Decimal, kind table.Type) (any, error) {
	if kind == table.Integer {
		if !value.BigInt().IsInt64() {
			return nil, blockFailure(
				"Абсолютная дельта выходит за диапазон целого числа.",
			)
		}

		return value.IntPart(), nil
	}

	number := value.InexactFloat64()
	if !finite(number) {
		return nil, blockFailure("Абсолютная дельта выходит за диапазон числа.")
	}

	return number, nil
}

func metricDeltaColor(sign int, good string) (string, error) {
	switch good {
	case "":
		return "", nil
	case "up", "down":
	default:
		return "", blockFailure("Неизвестное направление сравнения метрики.")
	}

	if sign == 0 {
		return "", nil
	}

	if (sign > 0) == (good == "up") {
		return resolvePaletteColor("green")
	}

	return resolvePaletteColor("red")
}

func resolveSpark(
	ctx context.Context,
	tables map[string]table.Table,
	request layout.Spark,
) (*SparkView, error) {
	source, found := tables[request.Table]
	if !found {
		return nil, blockFailure("Входная таблица мини-графика недоступна.")
	}

	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, err
	}

	x, xFound := index[request.X]
	y, yFound := index[request.Y]

	if !xFound || !yFound {
		path := "/spark/y"
		if !xFound {
			path = "/spark/x"
		}

		return nil, withBlockPath(
			blockFailure(
				"Колонка мини-графика отсутствует во входной таблице.",
			),
			path,
		)
	}

	if !numericTableColumn(source.Columns[y].Type) {
		return nil, withBlockPath(
			blockFailure("Мини-график требует числовую колонку Y."),
			"/spark/y",
		)
	}

	spark := &SparkView{
		XType:  source.Columns[x].Type,
		YType:  source.Columns[y].Type,
		Points: make([]SparkPoint, len(source.Rows)),
	}
	for i, row := range source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		spark.Points[i] = SparkPoint{X: row[x], Y: row[y]}
	}

	return spark, nil
}
