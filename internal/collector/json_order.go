package collector

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// JSONField хранит имя поля и его исходное JSON-значение.
type JSONField struct {
	Name  string
	Value json.RawMessage
}

// JSONFields декодирует поля JSON-объекта в порядке ответа.
func JSONFields(raw json.RawMessage) ([]JSONField, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))

	start, err := dec.Token()
	if err != nil {
		return nil, err
	}

	if start != json.Delim('{') {
		return nil, errors.New("expected JSON object")
	}

	var fields []JSONField

	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return nil, err
		}

		key, ok := name.(string)
		if !ok {
			return nil, errors.New("expected JSON object field name")
		}

		field := JSONField{Name: key}
		if err := dec.Decode(&field.Value); err != nil {
			return nil, err
		}

		fields = append(fields, field)
	}

	if _, err := dec.Token(); err != nil {
		return nil, err
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("extra data after JSON object")
	}

	return fields, nil
}

// ColumnOrder запоминает имена колонок в порядке первого появления.
type ColumnOrder struct {
	Names []string
	seen  map[string]bool
}

// Add добавляет ещё не встречавшиеся имена.
func (o *ColumnOrder) Add(names ...string) {
	if o.seen == nil {
		o.seen = make(map[string]bool)
	}

	for _, name := range names {
		if !o.seen[name] {
			o.seen[name] = true
			o.Names = append(o.Names, name)
		}
	}
}

// StringFields декодирует строковые поля и сохраняет их порядок.
type StringFields struct {
	Values map[string]string
	Names  []string
}

// UnmarshalJSON читает метки или аннотации из ответа API.
func (s *StringFields) UnmarshalJSON(raw []byte) error {
	if err := json.Unmarshal(raw, &s.Values); err != nil || s.Values == nil {
		return err
	}

	fields, err := JSONFields(raw)
	if err != nil {
		return err
	}

	for _, field := range fields {
		s.Names = append(s.Names, field.Name)
	}

	return nil
}
