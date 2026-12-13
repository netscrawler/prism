package layout

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

var compiledReportSchema = sync.OnceValues(compileReportSchema)

const (
	schemaErrorCode = "schema"
	layoutRowsPath  = "/layout/rows"
)

// ValidateJSON проверяет схему свойств узла, чтение модели и ширину строк.
func ValidateJSON(data []byte) error {
	_, err := decodeReport(data)

	return err
}

func decodeReport(data []byte) (Report, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return Report{}, fmt.Errorf("decode snk.report: %w", err)
	}

	schema, err := compiledReportSchema()
	if err != nil {
		return Report{}, fmt.Errorf("compile snk.report schema: %w", err)
	}

	if err := schema.Validate(doc); err != nil {
		if validation, ok := errors.AsType[*jsonschema.ValidationError](
			err,
		); ok {
			locateAdditionalFields(validation)
		}

		return Report{}, err
	}

	var report Report

	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, fmt.Errorf("decode snk.report model: %w", err)
	}

	return report, validateWidths(report.Layout)
}

func compileReportSchema() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(JSONSchema()))
	if err != nil {
		return nil, err
	}

	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(reportSchemaID, doc); err != nil {
		return nil, err
	}

	return compiler.Compile(reportSchemaID)
}

func locateAdditionalFields(validation *jsonschema.ValidationError) {
	for _, cause := range validation.Causes {
		locateAdditionalFields(cause)
	}

	extra, ok := validation.ErrorKind.(*kind.AdditionalProperties)
	if !ok {
		return
	}

	if len(extra.Properties) == 1 {
		validation.InstanceLocation = slices.Concat(
			validation.InstanceLocation,
			extra.Properties,
		)

		return
	}

	for _, field := range slices.Sorted(slices.Values(extra.Properties)) {
		located := *validation

		located.InstanceLocation = slices.Concat(
			validation.InstanceLocation,
			[]string{field},
		)
		located.ErrorKind = &kind.AdditionalProperties{
			Properties: []string{field},
		}
		located.Causes = nil
		validation.Causes = append(validation.Causes, &located)
	}
}

func validateWidths(layout Layout) error {
	issues := validateRows(nil, layout.Rows, layoutRowsPath)

	for i, tab := range layout.Tabs {
		issues = validateRows(issues, tab.Rows, tabPath(i)+"/rows")
	}

	return errors.Join(issues...)
}

func validateRows(issues []error, rows []Row, path string) []error {
	for i, row := range rows {
		total := 0

		for _, block := range row.Blocks {
			total += block.Width
		}

		if total > GridWidth {
			issues = append(issues, FieldError{
				Path: fmt.Sprintf("%s/%d/blocks", path, i),
				Code: schemaErrorCode,
				Message: fmt.Sprintf(
					"Суммарная ширина блоков превышает %d.",
					GridWidth,
				),
			})
		}
	}

	return issues
}
