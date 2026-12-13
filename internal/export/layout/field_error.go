package layout

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// FieldError содержит ошибку проверки и путь к полю в формате JSON Pointer.
type FieldError struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error возвращает путь и описание ошибки.
func (e FieldError) Error() string {
	return e.Path + ": " + e.Message
}

var pointerEscape = strings.NewReplacer("~", "~0", "/", "~1")

func schemaErrors(issues []FieldError, err error) []FieldError {
	group, grouped := errors.AsType[interface {
		error
		Unwrap() []error
	}](err)
	if grouped {
		for _, cause := range group.Unwrap() {
			issues = schemaErrors(issues, cause)
		}

		return issues
	}

	if e, ok := errors.AsType[FieldError](err); ok {
		return append(issues, e)
	}

	if e, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
		before := len(issues)

		issues = schemaCauseErrors(issues, e)
		if len(issues) > before {
			return issues
		}
	}

	var path string

	if e, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		path = string(e.JSONPointer)
	} else if e, ok := errors.AsType[*json.SemanticError](err); ok {
		path = string(e.JSONPointer)
	}

	return append(issues, FieldError{
		Path:    path,
		Code:    schemaErrorCode,
		Message: "Некорректное описание свойств snk.report.",
	})
}

func schemaCauseErrors(
	issues []FieldError,
	cause *jsonschema.ValidationError,
) []FieldError {
	if len(cause.Causes) > 0 {
		for _, child := range cause.Causes {
			issues = schemaCauseErrors(issues, child)
		}

		return issues
	}

	path := jsonPointer(cause.InstanceLocation)
	message := "Значение не соответствует схеме."

	switch descriptor := cause.ErrorKind.(type) {
	case *kind.FalseSchema:
		return issues
	case *kind.Required:
		for _, property := range descriptor.Missing {
			issues = append(issues, FieldError{
				Path:    path + "/" + pointerEscape.Replace(property),
				Code:    schemaErrorCode,
				Message: "Отсутствует обязательное поле.",
			})
		}

		return issues

	case *kind.AdditionalProperties:
		message = "Неизвестное поле."
	case *kind.Type:
		message = "Тип значения не соответствует схеме."
	case *kind.OneOf:
		message = "Нужно выбрать один вариант структуры."
	}

	return append(
		issues,
		FieldError{Path: path, Code: schemaErrorCode, Message: message},
	)
}

func jsonPointer(tokens []string) string {
	var path strings.Builder

	for _, token := range tokens {
		path.WriteByte('/')
		path.WriteString(pointerEscape.Replace(token))
	}

	return path.String()
}

func sortFieldErrors(issues []FieldError) []FieldError {
	slices.SortFunc(issues, func(a, b FieldError) int {
		return cmp.Or(
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Code, b.Code),
			cmp.Compare(a.Message, b.Message),
		)
	})

	return slices.Compact(issues)
}
