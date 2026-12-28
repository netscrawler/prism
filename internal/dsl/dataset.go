package dsl

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"sync"

	"prism/internal/component"
	"prism/internal/export/table"
	"prism/internal/params"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Dataset задаёт граф набора и таблицы, доступные его потребителям.
type Dataset struct {
	SchemaVersion int             `json:"schema_version"`
	Parameters    []params.Decl   `json:"parameters,omitempty"`
	Nodes         []Node          `json:"nodes"`
	Outputs       []DatasetOutput `json:"outputs"`
	XUI           jsontext.Value  `json:"x-ui,omitempty"`
}

// DatasetOutput выбирает одну именованную таблицу узла.
type DatasetOutput struct {
	Node    string         `json:"node"`
	Table   string         `json:"table"`
	Columns []table.Column `json:"columns,omitempty"`
}

const (
	// DatasetSource обозначает источник, доступный только в графе набора.
	DatasetSource = "src.dataset"
)

var datasetSource = component.Def{
	Name: DatasetSource, Kind: component.Source, Outputs: 1,
	Schema: func() schema {
		return objectSchema(schema{
			"dataset_id": schema{
				typeKey:    stringType,
				patternKey: `^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`,
				notKey: schema{
					constKey: "00000000-0000-0000-0000-000000000000",
				},
			},
			tableKey:  schema{typeKey: stringType, minLengthKey: 1},
			"version": schema{typeKey: integerType, minimumKey: 1},
			"references": schema{
				typeKey: objectType,
				additionalKey: schema{
					typeKey:      stringType,
					minLengthKey: 1,
				},
			},
			"constants": schema{
				typeKey: objectType,
				additionalKey: schema{
					typeKey: []string{stringType, numberType, booleanType},
				},
			},
		}, "dataset_id", tableKey)
	},
}

var datasetSchema = sync.OnceValue(func() *jsonschema.Schema {
	output := objectSchema(schema{
		"columns": schema{typeKey: arrayType, itemsKey: objectSchema(schema{
			nameKey: resourceNameSchema(),
			typeKey: schema{typeKey: stringType, enumKey: []table.Type{
				table.String, table.Integer, table.Number, table.Boolean,
				table.Date, table.DateTime, table.Duration,
			}},
		}, nameKey, "type")},
		"node":   schema{typeKey: stringType, patternKey: NodeIDPattern},
		tableKey: schema{typeKey: stringType, minLengthKey: 1},
	}, "node", tableKey)
	root := objectSchema(schema{
		"schema_version": schema{typeKey: integerType, constKey: Version},
		"parameters": schema{
			typeKey:  arrayType,
			itemsKey: parameterSchema(),
		},
		nodesKey: nodesSchema(
			append(slices.Clip(reportComponents), datasetSource),
		),
		"outputs": schema{
			typeKey:    arrayType,
			"minItems": 1,
			itemsKey:   output,
		},
		"x-ui": schema{typeKey: objectType},
	}, "schema_version", nodesKey, "outputs")
	_, compiled := compileSchema(root)

	return compiled
})

// ValidateDataset проверяет полный граф набора и ссылки на выходные таблицы.
func ValidateDataset(
	raw []byte,
	ctx ValidationContext,
) (Dataset, ValidationResult) {
	var d Dataset

	if err := json.Unmarshal(
		raw,
		&d,
		json.RejectUnknownMembers(true),
		strictTypes,
	); err != nil {
		return Dataset{}, NewValidationResult([]FieldError{decodeError(err)})
	}

	if issue := checkEnvelope(d.SchemaVersion, d.XUI); issue != nil {
		return Dataset{}, NewValidationResult([]FieldError{*issue})
	}

	if issues := validateSchema(raw, datasetSchema()); len(issues) > 0 {
		return Dataset{}, NewValidationResult(issues)
	}

	g := validateGraph(d.Nodes, d.Parameters, ctx)
	for i, node := range d.Nodes {
		if node.Component == reportOutput {
			g.issues = addIssue(
				g.issues,
				nodePath(i).AppendToken(componentKey),
				"invalid_dataset_component",
				"Узел отчёта недоступен в наборе данных.",
			)
		}
	}

	for _, issue := range params.ValidateDeclarations(d.Parameters) {
		g.issues = append(g.issues, FieldError(issue))
	}

	g.checkDatasetOutputs(d.Outputs)

	if len(g.issues) > 0 {
		return Dataset{}, NewValidationResult(g.issues)
	}

	return d, NewValidationResult(nil)
}

func (g *graph) checkDatasetOutputs(outputs []DatasetOutput) {
	seen := make(map[string]bool, len(outputs))
	for i, out := range outputs {
		path := jsontext.Pointer("/outputs").AppendToken(strconv.Itoa(i))
		node, ok := g.indexes[out.Node]

		switch {
		case !ok:
			g.issues = addIssue(
				g.issues,
				path.AppendToken("node"),
				"unknown_output_node",
				"Узел не найден.",
			)

		case seen[out.Table]:
			g.issues = addIssue(
				g.issues,
				path.AppendToken(tableKey),
				"table_name_conflict",
				"Имя выходной таблицы уже используется.",
			)

		case !slices.ContainsFunc(g.outputs[node], func(t tableOutput) bool { return t.name == out.Table }):
			g.issues = addIssue(
				g.issues,
				path.AppendToken(tableKey),
				"unknown_output_table",
				"Узел не объявляет такую таблицу.",
			)

		default:
			seen[out.Table] = true
		}
	}
}
