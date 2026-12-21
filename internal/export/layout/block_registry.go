package layout

import (
	"maps"

	"prism/internal/export/format"
)

const (
	tableField = "table"
)

func init() {
	Register(BlockDef{BlockTypeTable, tableSchema, blockFormats(FormatCSV)})
	Register(BlockDef{BlockTypeChart, chartSchema, blockFormats()})
	Register(BlockDef{BlockTypeMetric, metricSchema, blockFormats(FormatText)})
	Register(BlockDef{BlockTypeText, textSchema, blockFormats(FormatText)})
	Register(
		BlockDef{BlockTypeHeading, headingSchema, blockFormats(FormatText)},
	)
	Register(BlockDef{BlockTypeDivider, dividerSchema, blockFormats()})
}

func blockFormats(extra ...Format) map[Format]bool {
	formats := make(map[Format]bool)
	for _, format := range append([]Format{FormatHTML, FormatPDF, FormatPNG, FormatXLSX}, extra...) {
		formats[format] = true
	}

	return formats
}

func blockSchema(
	kind BlockType,
	fields map[string]Schema,
	required ...string,
) Schema {
	minHeight := 24
	if kind == BlockTypeChart {
		minHeight = 160
	}

	properties := map[string]Schema{
		"height_px": {
			schemaType:    schemaInteger,
			schemaMinimum: minHeight,
			schemaMaximum: 480,
		},
		idField:    fieldReference(),
		schemaType: {schemaConst: kind},
		"w": {
			schemaType:    schemaInteger,
			schemaMinimum: 1,
			schemaMaximum: GridWidth,
		},
	}
	maps.Copy(properties, fields)

	return objectSchema(
		properties,
		append([]string{idField, schemaType, "w"}, required...)...)
}

func tableSchema() Schema {
	return blockSchema(BlockTypeTable, map[string]Schema{
		tableField: fieldReference(),
		titleField: {schemaType: schemaString},
		"columns":  arraySchema(schemaRef("column")),
		"sort":     arraySchema(schemaRef("sort")),
		"limit":    {schemaType: schemaInteger, schemaMinimum: 0},
		"group_by": fieldReference(),
		"totals": {
			schemaType: "object",
			schemaAdditionalProperties: stringEnum(
				"sum",
				"avg",
				"min",
				"max",
				"count",
			),
		},
		"conditional": arraySchema(schemaRef("condition")),
		"on_click":    schemaRef("onClick"),
	}, tableField)
}

func metricSchema() Schema {
	properties := formatProperties()
	maps.Copy(properties, map[string]Schema{
		tableField: fieldReference(),
		"field":    fieldReference(),
		"label":    {schemaType: schemaString},
		"compare":  fieldReference(),
		"good":     stringEnum("up", "down"),
		"spark":    schemaRef("spark"),
	})

	return withFormatScale(
		blockSchema(BlockTypeMetric, properties, tableField, "field"),
	)
}

const (
	formatField = "format"
	scaleField  = "scale"
)

func formatProperties() map[string]Schema {
	return map[string]Schema{
		formatField: stringEnum(
			format.Number,
			format.Integer,
			format.Percent,
			format.Money,
			format.Date,
			format.DateTime,
			format.Duration,
			format.Text,
		),
		"decimals": {
			schemaType:    schemaInteger,
			schemaMinimum: 0,
			schemaMaximum: format.MaxCodeLength,
		},
		"prefix": {schemaType: schemaString},
		"suffix": {schemaType: schemaString},
		scaleField: {schemaType: schemaNumber, "enum": []float64{
			1, format.ScaleThousands, format.ScaleMillions, format.ScalePercent,
		}},
		"currency": stringEnum("RUB", "USD", "EUR"),
		"date_style": stringEnum(
			format.Short,
			format.Long,
			format.Month,
			format.Time,
			format.DateTime,
		),
		"null_text": {schemaType: schemaString},
	}
}

func withFormatScale(schema Schema) Schema {
	schema["if"] = Schema{
		schemaRequired: []string{formatField},
		schemaProperties: map[string]Schema{
			formatField: {schemaConst: format.Percent},
		},
	}
	schema["else"] = Schema{
		schemaProperties: map[string]Schema{
			scaleField: {"not": Schema{schemaConst: format.ScalePercent}},
		},
	}

	return schema
}

func textSchema() Schema {
	return blockSchema(
		BlockTypeText,
		map[string]Schema{"text": fieldReference()},
		"text",
	)
}

func headingSchema() Schema {
	return blockSchema(BlockTypeHeading, map[string]Schema{
		"text": fieldReference(),
	}, "text")
}

func dividerSchema() Schema {
	return blockSchema(BlockTypeDivider, nil)
}
