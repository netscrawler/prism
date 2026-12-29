package dsl

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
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
	Retention         *DatasetRetention       `json:"retention,omitempty"`
	StorageConnection string                  `json:"storage_connection,omitempty"`
	SchemaVersion     int                     `json:"schema_version"`
	Materialization   *DatasetMaterialization `json:"materialization,omitempty"`
	Cache             *DatasetCache           `json:"cache,omitempty"`
	Parameters        []params.Decl           `json:"parameters,omitempty"`
	Nodes             []Node                  `json:"nodes"`
	Outputs           []DatasetOutput         `json:"outputs"`
	XUI               jsontext.Value          `json:"x-ui,omitempty"`
}

// DatasetRetention ограничивает историю каждого сохранённого результата.
type DatasetRetention struct {
	MaxVersions   int `json:"max_versions,omitzero"`
	MaxAgeSeconds int `json:"max_age_seconds,omitzero"`
}

// DatasetCache задаёт срок хранения и политику выдачи при сбое обновления.
type DatasetCache struct {
	TTLSeconds    int    `json:"ttl_seconds"`
	OnError       string `json:"on_error,omitempty"`
	MaxAgeSeconds int    `json:"max_age_seconds,omitzero"`
}

// DatasetOutput выбирает одну именованную таблицу узла.
type DatasetOutput struct {
	Node    string         `json:"node"`
	Table   string         `json:"table"`
	Columns []table.Column `json:"columns,omitempty"`
}

const (
	columnsKey       = "columns"
	maxAgeSecondsKey = "max_age_seconds"
	// DatasetSource обозначает опубликованную таблицу набора в графе отчёта или набора.
	DatasetSource = component.DatasetSource
	// DatasetLastSuccess разрешает выдачу последнего успеха при сбое обновления.
	DatasetLastSuccess = "last_success"
)

var datasetSchema = sync.OnceValue(func() *jsonschema.Schema {
	output := objectSchema(schema{
		columnsKey: schema{typeKey: arrayType, itemsKey: objectSchema(schema{
			nameKey: resourceNameSchema(),
			typeKey: schema{typeKey: stringType, enumKey: []table.Type{
				table.String, table.Integer, table.Number, table.Boolean,
				table.Date, table.DateTime, table.Duration,
			}},
		}, nameKey, "type")},
		nodeKey:  schema{typeKey: stringType, patternKey: NodeIDPattern},
		tableKey: schema{typeKey: stringType, minLengthKey: 1},
	}, nodeKey, tableKey)
	positiveInt := schema{
		typeKey:    integerType,
		minimumKey: 1,
		maximumKey: math.MaxInt32,
	}
	policy := schema{
		typeKey: stringType,
		enumKey: []string{"block", DatasetLastSuccess},
	}
	retention := objectSchema(schema{
		"max_versions":   positiveInt,
		maxAgeSecondsKey: positiveInt,
	})

	retention["minProperties"] = 1

	root := objectSchema(schema{
		"retention":          retention,
		"storage_connection": resourceNameSchema(),
		"materialization":    materializationSchema(positiveInt, policy),
		"cache": objectSchema(schema{
			"ttl_seconds":    positiveInt,
			"on_error":       policy,
			maxAgeSecondsKey: positiveInt,
		}, "ttl_seconds"),
		schemaVersionKey: schema{typeKey: integerType, constKey: Version},
		"parameters": schema{
			typeKey:  arrayType,
			itemsKey: parameterSchema(),
		},
		nodesKey: nodesSchema(reportComponents),
		"outputs": schema{
			typeKey:    arrayType,
			"minItems": 1,
			itemsKey:   output,
		},
		"x-ui": schema{typeKey: objectType},
	}, schemaVersionKey, nodesKey, "outputs")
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

	decls, err := d.ExecutionParameters()
	if err != nil {
		return Dataset{}, NewValidationResult(
			addIssue(
				nil,
				"/materialization/incremental",
				"invalid_materialization",
				err.Error(),
			),
		)
	}

	g := validateGraph(d.Nodes, decls, ctx)
	if c := d.Cache; c != nil {
		switch {
		case c.OnError == DatasetLastSuccess && c.MaxAgeSeconds <= c.TTLSeconds:
			g.issues = addIssue(
				g.issues,
				"/cache/max_age_seconds",
				"invalid_cache_age",
				"Предельный возраст данных должен превышать срок действия кеша.",
			)

		case c.OnError != DatasetLastSuccess && c.MaxAgeSeconds != 0:
			g.issues = addIssue(
				g.issues,
				"/cache/max_age_seconds",
				"invalid_cache_age",
				"Предельный возраст задаётся только для выдачи последнего успеха.",
			)
		}
	}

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

	if d.Materialization != nil && len(g.issues) == 0 {
		if err := d.validateMaterialization(); err != nil {
			g.issues = addIssue(
				g.issues,
				"/materialization",
				"invalid_materialization",
				err.Error(),
			)
		}
	}

	g.checkDatasetOutputs(d.Outputs)

	if d.Retention != nil && d.Cache == nil && d.Materialization == nil {
		g.issues = addIssue(
			g.issues,
			"/retention",
			"invalid_retention",
			"Выберите кеширование или материализацию.",
		)
	}

	if d.StorageConnection != "" {
		if d.Cache == nil && d.Materialization == nil {
			g.issues = addIssue(
				g.issues,
				"/storage_connection",
				"invalid_storage",
				"Выберите кеширование или материализацию.",
			)
		}

		for _, out := range d.Outputs {
			for _, col := range out.Columns {
				if len(col.Name) > 63 ||
					slices.Contains(
						[]string{
							"_prism_row",
							"ctid",
							"tableoid",
							"xmin",
							"xmax",
							"cmin",
							"cmax",
						},
						col.Name,
					) {
					g.issues = addIssue(
						g.issues,
						"/outputs",
						"invalid_storage_column",
						"Имя колонки PostgreSQL ограничено 63 байтами. Служебные имена PostgreSQL и _prism_row зарезервированы.",
					)
				}
			}
		}
	}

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
				path.AppendToken(nodeKey),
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
