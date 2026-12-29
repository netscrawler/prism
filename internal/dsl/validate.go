package dsl

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"

	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/export/layout"
	"prism/internal/params"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// ValidationContext описывает доступные справочники для проверки DSL.
type ValidationContext struct {
	// ConnectionKinds возвращает виды подключений с заданным именем, если они известны.
	ConnectionKinds func(name string) []connection.Kind
	branch          bool
}

// ValidationResult содержит результат и первые 100 отсортированных ошибок.
type ValidationResult struct {
	Valid     bool         `json:"valid"`
	Fields    []FieldError `json:"fields"`
	Truncated bool         `json:"truncated,omitempty"`
}

// Validate разбирает DSL и проверяет схему, параметры, связи и свойства узлов.
// При ошибках вместо частично проверенного отчёта возвращается нулевой [Report].
func Validate(raw []byte, ctx ValidationContext) (Report, ValidationResult) {
	report, err := Parse(raw)
	if err != nil {
		issue, _ := errors.AsType[FieldError](err)

		return Report{}, NewValidationResult([]FieldError{issue})
	}

	schemaFor := reportSchema
	if ctx.branch {
		schemaFor = branchSchema
	}

	_, compiled := schemaFor()
	if issues := validateSchema(raw, compiled); len(issues) > 0 {
		return Report{}, NewValidationResult(issues)
	}

	issues := validateGraph(report.Nodes, report.Parameters, ctx).issues
	if len(issues) == 0 && len(report.Recipients) > 0 &&
		!hasDeliveryFormat(report.Nodes) {
		issues = addIssue(
			issues,
			"/recipients",
			"nothing_to_deliver",
			"Для получателей указан только формат HTML. Добавьте формат для доставки.",
		)
	}

	paramIssues := params.ValidateDeclarations(report.Parameters)
	if len(paramIssues) == 0 && len(report.Crons) > 0 &&
		params.RequiresRequest(report.Parameters) {
		_, paramIssues = params.Validate(report.Parameters, nil)
	}

	for _, issue := range paramIssues {
		issues = append(issues, FieldError(issue))
	}

	if len(issues) > 0 {
		return Report{}, NewValidationResult(issues)
	}

	return report, NewValidationResult(nil)
}

func validateSchema(raw []byte, compiled *jsonschema.Schema) []FieldError {
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []FieldError{decodeError(err)}
	}

	return validateInstance(instance, compiled)
}

func validateInstance(instance any, compiled *jsonschema.Schema) []FieldError {
	nodes, ok := schemaValue(instance, nodesKey).([]any)
	if !ok {
		nodes = nil
	}

	if issues := expressionLimits(nodes); len(issues) > 0 {
		return issues
	}

	if err := compiled.Validate(instance); err != nil {
		if cause, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
			issues := schemaIssues(nil, nodes, cause)
			if len(issues) > 0 {
				return issues
			}
		}

		return []FieldError{
			{
				Code:    "invalid_schema",
				Message: "Описание не соответствует схеме.",
			},
		}
	}

	return nil
}

func hasDeliveryFormat(nodes []Node) bool {
	return slices.ContainsFunc(
		ReportFormats(nodes),
		func(format layout.Format) bool {
			return format != layout.FormatHTML
		},
	)
}

// ReportFormats перечисляет форматы выходных узлов отчёта.
func ReportFormats(nodes []Node) []layout.Format {
	var formats []layout.Format

	for _, node := range nodes {
		if node.Component != reportOutput {
			continue
		}

		var properties struct {
			Formats []layout.Format `json:"formats"`
		}

		if err := json.Unmarshal(node.Properties, &properties); err != nil {
			continue
		}

		formats = append(formats, properties.Formats...)
	}

	return formats
}

// NewValidationResult сортирует, устраняет дубли и ограничивает число ошибок DSL.
func NewValidationResult(issues []FieldError) ValidationResult {
	if len(issues) == 0 {
		return ValidationResult{Valid: true, Fields: []FieldError{}}
	}

	slices.SortFunc(issues, func(a, b FieldError) int {
		return cmp.Or(
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Code, b.Code),
			cmp.Compare(a.Message, b.Message),
		)
	})

	issues = slices.Compact(issues)

	truncated := len(issues) > maxFieldErrors

	return ValidationResult{
		Fields:    issues[:min(len(issues), maxFieldErrors)],
		Truncated: truncated,
	}
}

func schemaIssues(
	issues []FieldError,
	nodes []any,
	cause *jsonschema.ValidationError,
) []FieldError {
	var path jsontext.Pointer

	for _, token := range cause.InstanceLocation {
		path = path.AppendToken(token)
	}

	switch reason := cause.ErrorKind.(type) {
	case *kind.OneOf:
		if cause.SchemaURL == nodeSchemaURL {
			return nodeSchemaIssues(issues, nodes, cause, path)
		}

		if len(cause.InstanceLocation) == 2 &&
			cause.InstanceLocation[0] == nodesKey {
			return addIssue(
				issues,
				path.AppendToken(connectionKey),
				"connection_choice",
				"Укажите подключение или прямой URL.",
			)
		}

		if operand, ok := operandBranch(nodes, cause.InstanceLocation); ok {
			if operand < 0 || operand >= len(cause.Causes) {
				return addIssue(
					issues,
					path,
					"invalid_schema",
					"Проверьте вид и значение операнда.",
				)
			}

			return schemaIssues(issues, nodes, cause.Causes[operand])
		}

		if len(cause.Causes) == 0 {
			return addIssue(
				issues,
				path,
				"invalid_schema",
				"Нужно выбрать один вариант структуры.",
			)
		}

	case *kind.Contains:
		return addIssue(
			issues,
			path,
			"missing_report_output",
			"Добавьте хотя бы один узел snk.report.",
		)

	case *kind.Required:
		for _, field := range reason.Missing {
			issues = addIssue(
				issues,
				path.AppendToken(field),
				"required_field",
				"Обязательное поле отсутствует.",
			)
		}

		return issues

	case *kind.AdditionalProperties:
		for _, field := range reason.Properties {
			issues = addIssue(
				issues,
				path.AppendToken(field),
				"unknown_field",
				"Неизвестное поле.",
			)
		}

		return issues

	case *kind.UniqueItems:
		return addIssue(
			issues, path.AppendToken(strconv.Itoa(reason.Duplicates[1])),
			"duplicate_reference", "Значение встречается несколько раз.",
		)

	case *kind.MinLength:
		if loc := cause.InstanceLocation; len(loc) == 4 && loc[0] == nodesKey &&
			loc[2] == propertiesKey && loc[3] == "script" && reason.Got == 0 {
			return addIssue(issues, path, "invalid_schema", "Введите код Lua.")
		}

	case *kind.MinItems, *kind.MaxItems:
		if path.LastToken() == inputsKey {
			return addIssue(
				issues,
				path,
				"input_count",
				"Число входов не соответствует правилам компонента.",
			)
		}

	case *kind.FalseSchema:
		// Ветки layout для других типов блоков дают ложную схему.
		return issues
	}

	if len(cause.Causes) == 0 {
		return addIssue(
			issues,
			path,
			"invalid_schema",
			"Значение не соответствует схеме.",
		)
	}

	for _, child := range cause.Causes {
		issues = schemaIssues(issues, nodes, child)
	}

	return issues
}

func nodeSchemaIssues(
	issues []FieldError,
	nodes []any,
	cause *jsonschema.ValidationError,
	path jsontext.Pointer,
) []FieldError {
	index, err := strconv.Atoi(path.LastToken())
	if err != nil || index < 0 || index >= len(nodes) {
		return addIssue(
			issues,
			path,
			"invalid_schema",
			"Некорректное описание узла.",
		)
	}

	name, ok := schemaValue(nodes[index], componentKey).(string)
	componentPath := path.AppendToken(componentKey)

	if !ok || name == "" {
		return addIssue(
			issues,
			componentPath,
			"required_field",
			"Укажите компонент узла.",
		)
	}

	branch := slices.IndexFunc(
		reportComponents,
		func(def component.Def) bool { return def.Name == name },
	)

	if branch < 0 {
		return addIssue(
			issues,
			componentPath,
			"unknown_component",
			"Неизвестный компонент.",
		)
	}

	return schemaIssues(issues, nodes, cause.Causes[branch])
}

func addIssue(
	issues []FieldError,
	path jsontext.Pointer,
	code, message string,
) []FieldError {
	return append(
		issues,
		FieldError{Path: string(path), Code: code, Message: message},
	)
}
