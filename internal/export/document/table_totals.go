package document

import (
	"context"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"time"

	"support_bot/internal/export/format"
	"support_bot/internal/export/table"

	"github.com/shopspring/decimal"
)

const (
	totalSum   = "sum"
	totalAvg   = "avg"
	totalMin   = "min"
	totalMax   = "max"
	totalCount = "count"
)

type totalField struct {
	name      string
	source    int
	operation string
	kind      table.Type
	spec      format.Spec
	numFmt    string
}

func resolveTotalFields(
	request map[string]string,
	source []table.Column,
	index map[string]int,
	columns []tableColumn,
) ([]totalField, error) {
	fields := make([]totalField, 0, len(request))
	for _, name := range slices.Sorted(maps.Keys(request)) {
		i, exists := index[name]
		if !exists {
			return nil, blockFailure(
				"Колонка итогов отсутствует во входной таблице.",
			)
		}

		kind := source[i].Type
		operation := request[name]

		spec, err := totalFormat(operation, kind, columnSpec(columns, i))
		if err != nil {
			return nil, err
		}

		code := format.ExcelNumFmt(spec)
		if code == "" {
			return nil, blockFailure("Не удалось применить формат итогов.")
		}

		fields = append(fields, totalField{
			name:      name,
			source:    i,
			kind:      kind,
			operation: operation,
			spec:      spec,
			numFmt:    code,
		})
	}

	return fields, nil
}

func totalFormat(
	operation string,
	kind table.Type,
	spec format.Spec,
) (format.Spec, error) {
	switch operation {
	case totalCount:
		return format.Spec{Kind: format.Integer}, nil
	case totalAvg, totalSum:
		if !numericTableColumn(kind) && kind != table.Duration {
			return format.Spec{}, blockFailure(
				"Сумма и среднее требуют числа или длительности.",
			)
		}

		if operation == totalAvg && kind == table.Integer {
			kind = table.Number
		}

	case totalMax, totalMin:
	default:
		return format.Spec{}, blockFailure("Неизвестный вид итога.")
	}

	return spec.WithDefault(kind), nil
}

func tableTotals(
	ctx context.Context,
	rows [][]any,
	fields []totalField,
	loc *time.Location,
) (map[string]Cell, error) {
	if len(fields) == 0 {
		return nil, nil //nolint:nilnil // Без настроенных итогов строка итогов не нужна.
	}

	result := make(map[string]Cell, len(fields))
	for _, field := range fields {
		value, err := totalValue(ctx, field, rows)
		if err != nil {
			return nil, err
		}

		result[field.name] = Cell{
			Raw:    value,
			Text:   format.FormatValue(value, field.spec, loc),
			NumFmt: field.numFmt,
		}
	}

	return result, nil
}

func totalValue(
	ctx context.Context,
	field totalField,
	rows [][]any,
) (any, error) {
	var (
		count   int64
		extreme any
	)

	sum := decimal.Zero

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		value := row[field.source]
		if value == nil {
			continue
		}

		count++

		switch field.operation {
		case totalSum, totalAvg:
			sum = sum.Add(decimalTableValue(value, field.kind))
		case totalMin:
			if extreme == nil || compareTableValues(value, extreme) < 0 {
				extreme = value
			}

		case totalMax:
			if extreme == nil || compareTableValues(value, extreme) > 0 {
				extreme = value
			}
		}
	}

	switch field.operation {
	case totalCount:
		return count, nil
	case totalMin, totalMax:
		return extreme, nil
	default:
		if count == 0 {
			return nil, nil //nolint:nilnil // Итог по одним NULL остаётся пустым.
		}

		return sumOrAverage(sum, field, count)
	}
}

func decimalTableValue(value any, kind table.Type) decimal.Decimal {
	if kind != table.Number {
		return decimal.NewFromInt(reflect.ValueOf(value).Int())
	}

	if v, ok := value.(float32); ok {
		return decimal.NewFromFloat32(v)
	}

	return decimal.NewFromFloat(reflect.ValueOf(value).Float())
}

func sumOrAverage(
	sum decimal.Decimal,
	field totalField,
	count int64,
) (any, error) {
	if field.kind == table.Duration ||
		(field.kind == table.Integer && field.operation == totalSum) {
		if field.operation == totalAvg {
			sum = sum.DivRound(decimal.NewFromInt(count), 0)
		}

		if !sum.BigInt().IsInt64() {
			return nil, blockFailure(
				"Итог выходит за диапазон значения колонки.",
			)
		}

		if field.kind == table.Duration {
			return time.Duration(sum.IntPart()), nil
		}

		return sum.IntPart(), nil
	}

	exact := sum.Rat()
	if field.operation == totalAvg {
		exact.Quo(exact, big.NewRat(count, 1))
	}

	value, _ := exact.Float64()
	if !finite(value) {
		return nil, blockFailure("Итог выходит за диапазон значения колонки.")
	}

	return value, nil
}
