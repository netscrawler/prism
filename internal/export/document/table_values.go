package document

import (
	"cmp"
	"math"
	"reflect"
	"time"

	"support_bot/internal/export/format"
	"support_bot/internal/export/table"
)

func prepareCellFormat(
	spec format.Spec,
	kind table.Type,
) (format.Spec, string, error) {
	spec = spec.WithDefault(kind)

	compatible := false

	switch spec.Kind {
	case format.Text:
		compatible = true
	case format.Number, format.Integer, format.Money, format.Percent:
		compatible = numericTableColumn(kind)
	case format.Date, format.DateTime:
		compatible = kind == table.Date || kind == table.DateTime
	case format.Duration:
		compatible = kind == table.Duration
	}

	if !compatible {
		return format.Spec{}, "", blockFailure(
			"Формат не подходит для типа колонки.",
		)
	}

	code := format.ExcelNumFmt(spec)
	if code == "" {
		return format.Spec{}, "", blockFailure(
			"Не удалось применить формат колонки.",
		)
	}

	return spec, code, nil
}

func numericTableColumn(kind table.Type) bool {
	return kind == table.Integer || kind == table.Number
}

func validTableValue(value any, kind table.Type) bool {
	switch value := value.(type) {
	case nil:
		return true
	case int, int8, int16, int32, int64:
		return kind == table.Integer
	case float32:
		return kind == table.Number && finite(float64(value))
	case float64:
		return kind == table.Number && finite(value)
	case string:
		return kind == table.String
	case bool:
		return kind == table.Boolean
	case time.Time:
		return kind == table.Date || kind == table.DateTime
	case time.Duration:
		return kind == table.Duration
	default:
		return false
	}
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

//nolint:errcheck // indexTable проверяет типы значений до сортировки и расчёта итогов.
func compareTableValues(left, right any) int {
	switch {
	case left == nil && right == nil:
		return 0
	case left == nil:
		return -1
	case right == nil:
		return 1
	}

	switch value := left.(type) {
	case string:
		return cmp.Compare(value, right.(string))
	case bool:
		if value == right.(bool) {
			return 0
		}

		if value {
			return 1
		}

		return -1

	case time.Time:
		return value.Compare(right.(time.Time))
	case int, int8, int16, int32, int64, time.Duration:
		return cmp.Compare(
			reflect.ValueOf(left).Int(),
			reflect.ValueOf(right).Int(),
		)

	default:
		return cmp.Compare(
			reflect.ValueOf(left).Float(),
			reflect.ValueOf(right).Float(),
		)
	}
}

func tableGroupKey(value any) any {
	switch value := value.(type) {
	case time.Time:
		return value.UTC()
	case int, int8, int16, int32, int64:
		return reflect.ValueOf(value).Int()
	case float32, float64:
		return reflect.ValueOf(value).Float()
	default:
		return value
	}
}
