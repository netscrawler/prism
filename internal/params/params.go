// Package params проверяет и разрешает параметры запуска отчёта.
package params

import (
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"slices"
	"strings"
)

type Type string

const (
	// SQLTableName — зарезервированное имя таблицы параметров запуска.
	SQLTableName = "_params"

	TypeString   Type = "string"
	TypeInteger  Type = "integer"
	TypeNumber   Type = "number"
	TypeBoolean  Type = "boolean"
	TypeDate     Type = "date"
	TypeDateTime Type = "datetime"
)

// Decl задаёт тип параметра и ограничения его значения.
type Decl struct {
	Name        string            `json:"name"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Type        Type              `json:"type"`
	Required    bool              `json:"required,omitzero"`
	Default     json.RawMessage   `json:"default,omitzero"`
	Enum        []json.RawMessage `json:"enum,omitzero"`
	OptionsFrom *OptionsFrom      `json:"options_from,omitempty"`
	Minimum     json.RawMessage   `json:"minimum,omitempty"`
	Maximum     json.RawMessage   `json:"maximum,omitempty"`
	Pattern     *string           `json:"pattern,omitzero"`
}

// OptionsFrom указывает колонку выходной таблицы для получения вариантов.
type OptionsFrom struct {
	Node  string `json:"node"`
	Table string `json:"table,omitempty"`
	Field string `json:"field"`
}

type Values map[string]any

type Source string

const (
	SourceRequest Source = "request"
	SourceDefault Source = "default"
)

type Snapshot struct {
	Values  Values            `json:"values"`
	Sources map[string]Source `json:"sources"`
}

// FieldError содержит код, описание и JSON Pointer к полю запроса.
type FieldError struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e FieldError) Error() string {
	return e.Path + ": " + e.Message
}

// Validate проверяет входные значения и применяет значения по умолчанию.
func Validate(
	decls []Decl,
	raw map[string]json.RawMessage,
) (Values, []FieldError) {
	snapshot, fields := Resolve(decls, raw, SourceRequest)

	return snapshot.Values, fields
}

// Resolve возвращает проверенные значения с их источниками и все ошибки.
// SourceDefault разрешает использовать только значения из объявлений.
func Resolve(
	decls []Decl,
	raw map[string]json.RawMessage,
	source Source,
) (Snapshot, []FieldError) {
	var fields []FieldError

	snapshot := Snapshot{
		Values:  make(Values, len(decls)),
		Sources: make(map[string]Source, len(decls)),
	}
	known := make(map[string]struct{}, len(decls))

	for _, decl := range decls {
		known[decl.Name] = struct{}{}

		input, supplied := raw[decl.Name]
		origin := SourceRequest

		if source != SourceRequest || !supplied {
			input, supplied = decl.Default, decl.Default != nil
			origin = SourceDefault
		}

		if !supplied {
			if decl.Required {
				fields = append(fields, fieldError(
					decl.Name, "param_missing", "Требуется значение параметра.",
				))
			}

			continue
		}

		value, issues := validateValue(decl, input)
		if len(issues) > 0 {
			fields = append(fields, issues...)

			continue
		}

		snapshot.Values[decl.Name] = value
		snapshot.Sources[decl.Name] = origin
	}

	for name := range raw {
		if _, ok := known[name]; !ok {
			fields = append(fields, fieldError(
				name, "param_unknown", "Неизвестный параметр.",
			))
		}
	}

	slices.SortStableFunc(fields, func(a, b FieldError) int {
		return cmp.Compare(a.Path, b.Path)
	})

	return snapshot, fields
}

// RequiresRequest сообщает, нужно ли передать обязательный параметр при запуске.
func RequiresRequest(decls []Decl) bool {
	return slices.ContainsFunc(decls, func(decl Decl) bool {
		return decl.Required && decl.Default == nil
	})
}

// IsSQLTableName учитывает регистр идентификаторов DuckDB только для ASCII.
func IsSQLTableName(name string) bool {
	return len(name) == len(SQLTableName) &&
		strings.EqualFold(name, SQLTableName)
}

func fieldError(name, code, message string) FieldError {
	const root jsontext.Pointer = "/params"

	return FieldError{
		Path:    string(root.AppendToken(name)),
		Code:    code,
		Message: message,
	}
}
