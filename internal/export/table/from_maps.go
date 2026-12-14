package table

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
)

// FromMaps строит типизированную таблицу. Поля отсортированы по nativeOrder,
// затем по первому появлению в строках. Новые поля одной строки идут в алфавитном порядке.
// Колонка с целыми и дробными числами становится number, с несовместимыми
// типами — string. Отсутствующие значения остаются nil, пустые колонки имеют тип string.
func FromMaps(rows []map[string]any, nativeOrder []string) (*Table, error) {
	names, err := mapColumnOrder(rows, nativeOrder)
	if err != nil {
		return nil, err
	}

	result := &Table{
		Columns: make([]Column, len(names)),
		Rows:    make([][]any, len(rows)),
	}
	for i := range result.Rows {
		result.Rows[i] = make([]any, len(names))
	}

	for colIndex, name := range names {
		kind, err := inferMapColumn(result.Rows, rows, colIndex, name)
		if err != nil {
			return nil, err
		}

		result.Columns[colIndex] = Column{Name: name, Type: kind}
	}

	return result, nil
}

func mapColumnOrder(
	rows []map[string]any,
	nativeOrder []string,
) ([]string, error) {
	names := make([]string, 0, len(nativeOrder))
	seen := make(map[string]bool, len(nativeOrder))

	for _, name := range nativeOrder {
		if seen[name] {
			return nil, fmt.Errorf("duplicate column %q", name)
		}

		seen[name] = true
		names = append(names, name)
	}

	for _, row := range rows {
		start := len(names)
		for name := range row {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}

		slices.Sort(names[start:])
	}

	return names, nil
}

func inferMapColumn(
	result [][]any,
	rows []map[string]any,
	index int,
	name string,
) (Type, error) {
	var kind Type

	for i, row := range rows {
		value, valueKind, err := normalizeMapValue(row[name])
		if err != nil {
			return "", fmt.Errorf("row %d, column %q: %w", i+1, name, err)
		}

		result[i][index] = value
		kind = mergeMapTypes(kind, valueKind)
	}

	if kind == "" {
		return String, nil
	}

	for i, row := range result {
		if row[index] == nil {
			continue
		}

		value, err := coerceMapValue(row[index], kind)
		if err != nil {
			return "", fmt.Errorf("row %d, column %q: %w", i+1, name, err)
		}

		row[index] = value
	}

	return kind, nil
}

func mergeMapTypes(kind, next Type) Type {
	switch {
	case kind == "":
		return next
	case next == "" || kind == next:
		return kind
	case kind == Integer && next == Number || kind == Number && next == Integer:
		return Number
	default:
		return String
	}
}

func coerceMapValue(value any, kind Type) (any, error) {
	if kind == Number {
		if integer, ok := value.(int64); ok {
			return float64(integer), nil
		}
	}

	if kind == String {
		if _, ok := value.(string); !ok {
			return jsonText(value)
		}
	}

	return value, nil
}

func normalizeMapValue(value any) (any, Type, error) {
	switch value := value.(type) {
	case nil:
		return nil, "", nil
	case time.Time:
		return value, DateTime, nil
	case time.Duration:
		return value, Duration, nil
	case json.Number:
		return normalizeJSONNumber(value)
	case json.RawMessage:
		if value == nil {
			return nil, "", nil
		}

		text, err := jsonText(value)

		return text, String, err

	default:
		return normalizeNativeValue(reflect.ValueOf(value))
	}
}

func normalizeJSONNumber(value json.Number) (any, Type, error) {
	if strings.ContainsAny(string(value), ".eE") {
		number, err := value.Float64()
		if err != nil {
			return nil, "", errors.New(
				"JSON number is outside the float64 range",
			)
		}

		return finiteNumber(number)
	}

	integer, err := value.Int64()
	if err != nil {
		return nil, "", errors.New("JSON integer is outside the int64 range")
	}

	return integer, Integer, nil
}

func normalizeNativeValue(value reflect.Value) (any, Type, error) {
	switch value.Kind() {
	case reflect.String:
		return value.String(), String, nil
	case reflect.Bool:
		return value.Bool(), Boolean, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int(), Integer, nil
	case reflect.Uint,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64:
		integer := value.Uint()
		if integer > math.MaxInt64 {
			return nil, "", errors.New(
				"unsigned integer is outside the int64 range",
			)
		}

		return int64(integer), Integer, nil

	case reflect.Float32, reflect.Float64:
		return finiteNumber(value.Float())
	case reflect.Slice:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return nil, "", errors.New("BLOB values are unsupported")
		}

		fallthrough

	case reflect.Map:
		if value.IsNil() {
			return nil, "", nil
		}

		fallthrough

	case reflect.Array, reflect.Struct:
		text, err := jsonText(value.Interface())

		return text, String, err

	default:
		return nil, "", fmt.Errorf("unsupported value type %s", value.Type())
	}
}

func finiteNumber(value float64) (any, Type, error) {
	if math.IsInf(value, 0) || math.IsNaN(value) {
		return nil, "", errors.New("number must be finite")
	}

	return value, Number, nil
}

func jsonText(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("cannot represent %T as JSON: %w", value, err)
	}

	return string(data), nil
}
