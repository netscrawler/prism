package params

import (
	"cmp"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"regexp"
	"slices"
	"time"
)

// Restore читает сохранённые типизированные значения и их исходные источники.
// Даты были сериализованы из time.Time, поэтому используют тот же формат, что datetime.
func Restore(
	decls []Decl,
	raw json.RawMessage,
) (Snapshot, error) {
	var persisted struct {
		Values  map[string]json.RawMessage `json:"values"`
		Sources map[string]Source          `json:"sources"`
	}

	if err := json.Unmarshal(raw, &persisted); err != nil {
		return Snapshot{}, err
	}

	snapshot := Snapshot{
		Values: make(Values, len(persisted.Values)), Sources: persisted.Sources,
	}
	for _, decl := range decls {
		raw, ok := persisted.Values[decl.Name]
		if !ok {
			continue
		}

		kind := decl.Type
		if kind == TypeDate {
			kind = TypeDateTime
		}

		value, err := parseValue(kind, raw)
		if err != nil {
			return Snapshot{}, fieldError(
				decl.Name,
				"param_type",
				"Недопустимый тип в снимке.",
			)
		}

		snapshot.Values[decl.Name] = value
	}

	return snapshot, nil
}

func validateValue(decl Decl, raw json.RawMessage) (any, []FieldError) {
	value, err := parseValue(decl.Type, raw)
	if err != nil {
		return nil, []FieldError{
			fieldError(
				decl.Name,
				"param_type",
				"Значение не соответствует типу параметра.",
			),
		}
	}

	var fields []FieldError

	if decl.Enum != nil &&
		!slices.ContainsFunc(decl.Enum, func(raw json.RawMessage) bool {
			option, err := parseValue(decl.Type, raw)

			return err == nil && value == option
		}) {
		fields = append(fields, fieldError(
			decl.Name, "param_enum", "Значение не входит в список допустимых.",
		))
	}

	if outsideRange(decl, value) {
		fields = append(fields, fieldError(
			decl.Name,
			"param_range",
			"Значение находится вне допустимого диапазона.",
		))
	}

	if decl.Pattern != nil {
		text, isString := value.(string)
		matches, err := regexp.MatchString(*decl.Pattern, text)

		if !isString || err != nil || !matches {
			fields = append(fields, fieldError(
				decl.Name,
				"param_pattern",
				"Значение не соответствует шаблону.",
			))
		}
	}

	return value, fields
}

func outsideRange(decl Decl, value any) bool {
	if decl.Minimum != nil {
		minimum, err := parseValue(decl.Type, decl.Minimum)
		if err != nil || compareValues(value, minimum) < 0 {
			return true
		}
	}

	if decl.Maximum != nil {
		maximum, err := parseValue(decl.Type, decl.Maximum)
		if err != nil || compareValues(value, maximum) > 0 {
			return true
		}
	}

	return false
}

// compareValues сравнивает значения, разобранные по одному числовому
// или календарному типу.
//
//nolint:errcheck // parseValue гарантирует одинаковый тип обоих значений.
func compareValues(left, right any) int {
	switch left := left.(type) {
	case int64:
		return cmp.Compare(left, right.(int64))
	case float64:
		return cmp.Compare(left, right.(float64))
	case time.Time:
		return left.Compare(right.(time.Time))
	default:
		return 0
	}
}

func parseValue(kind Type, raw json.RawMessage) (any, error) {
	switch kind {
	case TypeString:
		return parseScalar[string](raw)
	case TypeInteger:
		return parseScalar[int64](raw)
	case TypeNumber:
		return parseScalar[float64](raw)
	case TypeBoolean:
		return parseScalar[bool](raw)
	case TypeDate:
		return parseTime(time.DateOnly, raw)
	case TypeDateTime:
		return parseTime(time.RFC3339, raw)
	default:
		return nil, errors.New("unknown parameter type")
	}
}

func parseTime(layout string, raw json.RawMessage) (time.Time, error) {
	text, err := parseScalar[string](raw)
	if err != nil {
		return time.Time{}, err
	}

	return time.Parse(layout, text)
}

func parseScalar[T any](raw json.RawMessage) (T, error) {
	var value *T

	if err := jsonv2.Unmarshal(raw, &value); err != nil {
		return *new(T), err
	}

	if value == nil {
		return *new(T), errors.New("null parameter value")
	}

	return *value, nil
}
