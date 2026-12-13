// Package table описывает типизированные таблицы экспорта.
package table

import (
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
}

// Table содержит колонки и строки со значениями в порядке колонок.
type Table struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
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
