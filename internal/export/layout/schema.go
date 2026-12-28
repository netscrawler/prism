package layout

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

const (
	draft2020                  = "https://json-schema.org/draft/2020-12/schema"
	reportSchemaID             = "urn:prism:snk-report"
	schemaObject               = "object"
	schemaBoolean              = "boolean"
	schemaProperties           = "properties"
	schemaRequired             = "required"
	schemaOneOf                = "oneOf"
	schemaAdditionalProperties = "additionalProperties"

	idField        = "id"
	titleField     = "title"
	rowsField      = "rows"
	seriesField    = "series"
	chartKindField = "kind"
)

// JSONSchema возвращает схему свойств узла snk.report в формате JSON Schema 2020-12.
func JSONSchema() []byte {
	data, err := json.Marshal(reportSchema())
	if err != nil {
		panic(fmt.Errorf("encode snk.report schema: %w", err))
	}

	return data
}

func reportSchema() Schema {
	formats := nonEmptyArray(stringEnum(OutputFormats()...))

	formats["uniqueItems"] = true

	schema := objectSchema(map[string]Schema{
		titleField:  {schemaType: schemaString},
		"file_name": {schemaType: schemaString},
		"formats":   formats,
		"layout":    schemaRef("layout"),
	}, titleField, "formats", "layout")

	schema["$schema"] = draft2020
	schema["$id"] = reportSchemaID
	schema["$defs"] = map[string]Schema{
		"layout": layoutSchema(),
		"page": objectSchema(map[string]Schema{
			"orientation": stringEnum("portrait", "landscape"),
			titleField:    {schemaType: schemaString},
			"header":      {schemaType: schemaString},
			"footer":      {schemaType: schemaString},
		}, "orientation"),
		"tab": objectSchema(map[string]Schema{
			idField:    fieldReference(),
			titleField: {schemaType: schemaString},
			rowsField:  arraySchema(schemaRef("row")),
		}, idField, titleField, rowsField),
		"row": objectSchema(map[string]Schema{
			"blocks": arraySchema(schemaRef("block")),
		}, "blocks"),
		"block":      blockUnion(),
		"column":     columnSchema(),
		"sort":       sortSchema(),
		"condition":  conditionSchema(),
		"colorScale": colorScaleSchema(),
		"miniBar": objectSchema(
			map[string]Schema{colorName: colorSchema()},
		),
		seriesField:   seriesSchema(false),
		"comboSeries": seriesSchema(true),
		"threshold": objectSchema(map[string]Schema{
			"to":      {schemaType: schemaNumber},
			colorName: colorSchema(),
		}, "to", colorName),
		"spark":   sparkSchema(),
		"onClick": onClickSchema(),
	}

	return schema
}

// OutputFormats возвращает поддерживаемые движком форматы отчёта.
func OutputFormats() []string {
	formats := make(map[string]bool)

	for _, def := range blockDefs {
		for format, supported := range def.Formats {
			if supported {
				formats[string(format)] = true
			}
		}
	}

	return slices.Sorted(maps.Keys(formats))
}

func layoutSchema() Schema {
	schema := objectSchema(map[string]Schema{
		"page":    schemaRef("page"),
		"tabs":    arraySchema(schemaRef("tab")),
		rowsField: arraySchema(schemaRef("row")),
	}, "page")

	schema[schemaOneOf] = []Schema{
		{schemaRequired: []string{"tabs"}},
		{schemaRequired: []string{rowsField}},
	}

	return schema
}

func blockUnion() Schema {
	variants := make(map[string]Schema, len(blockDefs))
	for name, def := range blockDefs {
		variants[string(name)] = def.Schema()
	}

	return discriminatedUnion(schemaType, variants)
}

func chartSchema() Schema {
	variants := make(map[string]Schema, len(chartDefs))

	for name, def := range chartDefs {
		variants[string(name)] = chartKindSchema(def)
	}

	// Каркас графика проверяется и до выбора вида в редакторе.
	schema := blockSchema(BlockTypeChart, map[string]Schema{
		tableField:     fieldReference(),
		chartKindField: stringEnum(slices.Sorted(maps.Keys(variants))...),
	}, tableField, chartKindField)
	delete(schema, schemaAdditionalProperties)

	schema[schemaOneOf] = discriminatedUnion(chartKindField, variants)[schemaOneOf]

	return schema
}

func chartKindSchema(def ChartDef) Schema {
	if len(def.Alternatives) == 0 {
		return chartVariantSchema(def.Fields, nil)
	}

	alternatives := make([]Schema, 0, len(def.Alternatives))
	for _, alternative := range def.Alternatives {
		alternatives = append(
			alternatives,
			chartVariantSchema(def.Fields, alternative),
		)
	}

	return Schema{schemaOneOf: alternatives}
}

func chartVariantSchema(fields, alternative []Field) Schema {
	properties := map[string]Schema{
		tableField:     fieldReference(),
		chartKindField: fieldReference(),
		titleField:     {schemaType: schemaString},
		"legend":       stringEnum("none", "top", "bottom", "right"),
		"height":       stringEnum("s", "m", "l"),
		"on_click":     schemaRef("onClick"),
		"formats": {
			schemaType:      schemaObject,
			"propertyNames": fieldReference(),
			schemaAdditionalProperties: withFormatScale(
				objectSchema(formatProperties()),
			),
		},
	}
	required := []string{tableField, chartKindField}

	for _, field := range slices.Concat(fields, alternative) {
		properties[field.Name] = field.Schema
		if field.Required {
			required = append(required, field.Name)
		}
	}

	return blockSchema(BlockTypeChart, properties, required...)
}

func discriminatedUnion(property string, variants map[string]Schema) Schema {
	names := slices.Sorted(maps.Keys(variants))
	branches := make([]Schema, 0, len(variants))

	for _, name := range names {
		// В ошибку попадают ограничения только выбранной ветки.
		branches = append(branches, Schema{
			"if": Schema{
				schemaProperties: map[string]Schema{
					property: {schemaConst: name},
				},
				schemaRequired: []string{property},
			},
			"then": variants[name],
			"else": false,
		})
	}

	return Schema{
		schemaType:       schemaObject,
		schemaProperties: map[string]Schema{property: stringEnum(names...)},
		schemaRequired:   []string{property},
		schemaOneOf:      branches,
	}
}
