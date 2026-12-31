// Package table описывает типизированные таблицы экспорта.
package table

import (
	"reflect"
	"strings"
	"time"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
)

// Type задаёт тип значений в колонке.
type Type string

// Поддерживаемые типы колонок.
const (
	String   Type = "string"
	Integer  Type = "integer"
	Number   Type = "number"
	Boolean  Type = "boolean"
	Date     Type = "date"
	DateTime Type = "datetime"
	Duration Type = "duration"
)

// Column описывает имя и тип колонки.
type Column struct {
	Name string `json:"name"`
	Type Type   `json:"type"`

	// При повторной регистрации DECIMAL в DuckDB сохраняем исходный тип даже для NULL.
	DecimalWidth uint8 `json:"-"`
	DecimalScale uint8 `json:"-"`
}

// Table содержит колонки и строки со значениями в порядке колонок.
type Table struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// IdentifierKey нормализует регистр только для ASCII, как DuckDB.
func IdentifierKey(name string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}

		return r
	}, name)
}

// ValueKey нормализует сравнимое значение для группировки без потери типа.
func ValueKey(value any) any {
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

var celTypes = map[Type]ref.Type{
	String:   types.StringType,
	Integer:  types.IntType,
	Number:   types.DoubleType,
	Boolean:  types.BoolType,
	Date:     types.TimestampType,
	DateTime: types.TimestampType,
	Duration: types.DurationType,
}

// ToCEL адаптирует типизированное значение к CEL. Даты и время представлены
// time.Time, длительность — time.Duration, пустая ячейка — nil.
func ToCEL(kind Type, value any) ref.Val {
	expected, ok := celTypes[kind]
	if !ok {
		return types.NewErr("unknown table column type %q", kind)
	}

	if value == nil {
		return types.NullValue
	}

	adapted := types.DefaultTypeAdapter.NativeToValue(value)
	if adapted.Type() != expected {
		return types.NewErr("table column %q cannot store %T", kind, value)
	}

	return adapted
}
