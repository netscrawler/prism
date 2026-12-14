package params

import (
	"encoding/json"
	"encoding/json/jsontext"
	"regexp"
	"slices"
	"strconv"
)

// ValidateDeclarations проверяет ограничения объявлений после проверки схемы.
func ValidateDeclarations(decls []Decl) []FieldError {
	const root jsontext.Pointer = "/parameters"

	var fields []FieldError

	seen := make(map[string]struct{}, len(decls))
	for i, decl := range decls {
		path := root.AppendToken(strconv.Itoa(i))
		namePath := path.AppendToken("name")

		if decl.Name == "period_from" || decl.Name == "period_to" {
			fields = append(fields, declarationIssue(
				namePath,
				"reserved_parameter_name",
				"Имя параметра зарезервировано.",
			))
		}

		if _, exists := seen[decl.Name]; exists {
			fields = append(fields, declarationIssue(
				namePath,
				"duplicate_parameter_name",
				"Имя параметра уже используется.",
			))
		}

		seen[decl.Name] = struct{}{}
		fields = append(fields, validateDeclaration(decl, path)...)
	}

	return fields
}

func validateDeclaration(decl Decl, path jsontext.Pointer) []FieldError {
	var fields []FieldError

	if decl.Enum != nil {
		fields = append(fields, validateEnum(decl, path.AppendToken("enum"))...)
		if decl.OptionsFrom != nil {
			fields = append(fields, declarationIssue(
				path.AppendToken("options_from"),
				"parameter_options_conflict",
				"Укажите только одно поле: enum или options_from.",
			))
		}
	}

	if decl.Pattern != nil {
		patternPath := path.AppendToken("pattern")
		if decl.Type != TypeString {
			fields = append(fields, invalidConstraint(patternPath))
		} else if _, err := regexp.Compile(*decl.Pattern); err != nil {
			fields = append(fields, declarationIssue(
				patternPath,
				"param_pattern",
				"Некорректное регулярное выражение RE2.",
			))
		}
	}

	fields = append(fields, validateBounds(decl, path)...)
	if len(fields) == 0 && decl.Default != nil {
		_, issues := validateValue(decl, decl.Default)
		for _, issue := range issues {
			issue.Path = string(path.AppendToken("default"))
			fields = append(fields, issue)
		}
	}

	return fields
}

func validateEnum(decl Decl, path jsontext.Pointer) []FieldError {
	if decl.Type != TypeString && decl.Type != TypeInteger {
		return []FieldError{invalidConstraint(path)}
	}

	var fields []FieldError

	for i, option := range decl.Enum {
		if _, err := parseValue(decl.Type, option); err != nil {
			fields = append(fields, declarationIssue(
				path.AppendToken(strconv.Itoa(i)), "param_type",
				"Вариант значения не соответствует типу параметра.",
			))
		}
	}

	return fields
}

func validateBounds(decl Decl, path jsontext.Pointer) []FieldError {
	var fields []FieldError

	ordered := slices.Contains(
		[]Type{TypeInteger, TypeNumber, TypeDate, TypeDateTime}, decl.Type,
	)
	bounds := [...]struct {
		field string
		raw   json.RawMessage
	}{
		{"minimum", decl.Minimum},
		{"maximum", decl.Maximum},
	}

	var values [len(bounds)]any

	for i, bound := range bounds {
		if bound.raw == nil {
			continue
		}

		boundPath := path.AppendToken(bound.field)
		if !ordered {
			fields = append(fields, invalidConstraint(boundPath))

			continue
		}

		value, err := parseValue(decl.Type, bound.raw)
		if err != nil {
			fields = append(fields, declarationIssue(
				boundPath,
				"param_type",
				"Граница не соответствует типу параметра.",
			))

			continue
		}

		values[i] = value
	}

	if values[0] != nil && values[1] != nil &&
		compareValues(values[0], values[1]) > 0 {
		fields = append(fields, declarationIssue(
			path.AppendToken("maximum"), "param_range",
			"Верхняя граница меньше нижней.",
		))
	}

	return fields
}

func invalidConstraint(path jsontext.Pointer) FieldError {
	return declarationIssue(
		path, "invalid_parameter_constraint",
		"Ограничение неприменимо к этому типу параметра.",
	)
}

func declarationIssue(path jsontext.Pointer, code, message string) FieldError {
	return FieldError{Path: string(path), Code: code, Message: message}
}
