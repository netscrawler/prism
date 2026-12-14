package collector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type orderedField struct {
	name  string
	value any
}

type orderedArray struct {
	items []any
	raw   json.RawMessage
}

// JSONRow разворачивает объект в плоскую строку, сохраняя порядок полей.
func JSONRow(
	raw json.RawMessage,
	scalarColumn string,
	order *ColumnOrder,
	strip string,
) (map[string]any, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON row")
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	value, err := readOrdered(dec, raw)
	if err != nil {
		return nil, err
	}

	row := make(map[string]any)

	if obj, ok := value.([]orderedField); ok {
		flattenJSON("", obj, row, order, strip)
	} else {
		addJSONValue(scalarColumn, value, row, order)
	}

	return row, nil
}

func readOrdered(dec *json.Decoder, raw []byte) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}

	switch token {
	case json.Delim('{'):
		var fields []orderedField

		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}

			name, ok := key.(string)
			if !ok {
				return nil, errors.New("expected JSON object field name")
			}

			value, err := readOrdered(dec, raw)
			if err != nil {
				return nil, err
			}

			fields = append(fields, orderedField{name: name, value: value})
		}

		_, err := dec.Token()

		return fields, err

	case json.Delim('['):
		start := dec.InputOffset() - 1

		var items []any

		for dec.More() {
			value, err := readOrdered(dec, raw)
			if err != nil {
				return nil, err
			}

			items = append(items, value)
		}

		_, err := dec.Token()

		return orderedArray{
			items: items,
			raw:   raw[start:dec.InputOffset()],
		}, err

	default:
		return token, nil
	}
}

// JSONRecord декодирует объект, оставляя вложенные значения в исходном поле.
func JSONRecord(
	raw json.RawMessage,
	order *ColumnOrder,
) (map[string]any, error) {
	fields, err := JSONFields(raw)
	if err != nil {
		return nil, err
	}

	row := make(map[string]any, len(fields))

	for _, field := range fields {
		if err := readValue(field.Name, field.Value, row, order); err != nil {
			return nil, err
		}
	}

	return row, nil
}

func flattenJSON(
	prefix string,
	value any,
	row map[string]any,
	order *ColumnOrder,
	strip string,
) {
	if strip != "" {
		switch prefix {
		case strip:
			prefix = ""
		default:
			prefix = strings.TrimPrefix(prefix, strip+".")
		}
	}

	switch v := value.(type) {
	case []orderedField:
		for _, field := range v {
			key := field.name
			if prefix != "" {
				key = prefix + "." + key
			}

			flattenJSON(key, field.value, row, order, strip)
		}

	case orderedArray:
		// Только вложенные массивы объектов разворачиваются по индексам.
		if allObjects(v.items) {
			for i, item := range v.items {
				flattenJSON(
					fmt.Sprintf("%s.%d", prefix, i),
					item,
					row,
					order,
					strip,
				)
			}

			return
		}

		addJSONValue(prefix, v, row, order)

	default:
		addJSONValue(prefix, v, row, order)
	}
}

func addJSONValue(
	name string,
	value any,
	row map[string]any,
	order *ColumnOrder,
) {
	if array, ok := value.(orderedArray); ok {
		value = json.RawMessage(bytes.Clone(array.raw))
	}

	row[name] = value
	order.Add(name)
}

func readValue(
	prefix string,
	raw json.RawMessage,
	row map[string]any,
	order *ColumnOrder,
) error {
	var value any

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if err := dec.Decode(&value); err != nil {
		return err
	}

	row[prefix] = value
	order.Add(prefix)

	return nil
}

func allObjects(items []any) bool {
	for _, item := range items {
		if _, ok := item.([]orderedField); !ok {
			return false
		}
	}

	return true
}
