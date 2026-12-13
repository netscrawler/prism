package layout

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"support_bot/internal/export/format"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

var compiledReportSchema = sync.OnceValues(compileReportSchema)

const (
	schemaErrorCode = "schema"
	layoutRowsPath  = "/layout/rows"
)

// ValidateJSON проверяет схему свойств узла, ширину строк и коды форматов.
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

	return report, validateStructure(report.Layout)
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

func validateStructure(layout Layout) error {
	issues := validateRows(nil, layout.Rows, layoutRowsPath)

	for i, tab := range layout.Tabs {
		issues = validateRows(issues, tab.Rows, tabPath(i)+"/rows")
	}

	return errors.Join(issues...)
}

func validateRows(issues []error, rows []Row, path string) []error {
	for i, row := range rows {
		total := 0

		for j, block := range row.Blocks {
			total += block.Width

			blockPath := fmt.Sprintf("%s/%d/blocks/%d", path, i, j)

			if block.Type == BlockTypeMetric {
				issues = validateFormat(issues, block.Spec, blockPath)
			}

			if len(block.ChartOptions.Formats) != 0 {
				issues = validateChartFormats(issues, block, blockPath)
			}

			for k, column := range block.Columns {
				issues = validateFormat(
					issues,
					column.Spec,
					fmt.Sprintf("%s/columns/%d", blockPath, k),
				)
			}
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

func validateChartFormats(issues []error, block Block, path string) []error {
	fields := make([]string, 0, 9+len(block.Series))

	fields = append(fields,
		block.X, block.Y, block.Label, block.Value, block.Size, block.Parent,
		block.Source, block.Target, block.SplitBy,
	)

	for _, series := range block.Series {
		fields = append(fields, series.Field)
	}

	for _, field := range slices.Sorted(maps.Keys(block.ChartOptions.Formats)) {
		fieldPath := path + "/formats/" + pointerEscape.Replace(field)
		if !slices.Contains(fields, field) {
			issues = append(issues, FieldError{
				Path: fieldPath, Code: schemaErrorCode,
				Message: "Колонка не используется в графике.",
			})

			continue
		}

		issues = validateFormat(
			issues,
			block.ChartOptions.Formats[field],
			fieldPath,
		)
	}

	return issues
}

func validateFormat(issues []error, spec format.Spec, path string) []error {
	if spec == (format.Spec{}) {
		return issues
	}

	kinds := []string{spec.Kind}
	if spec.Kind == "" {
		kinds = []string{
			format.Number, format.Integer, format.Date, format.DateTime,
			format.Duration, format.Text,
		}
	}

	for _, kind := range kinds {
		spec.Kind = kind
		if format.ExcelNumFmt(spec) == "" {
			return append(issues, FieldError{
				Path:    path + "/format",
				Code:    schemaErrorCode,
				Message: "Код формата слишком длинный для Excel.",
			})
		}
	}

	return issues
}
