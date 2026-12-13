package layout

import "maps"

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
	properties := map[string]Schema{
		idField:    fieldReference(),
		schemaType: {schemaConst: kind},
		"w": {
			schemaType:    schemaInteger,
			schemaMinimum: 1,
			"maximum":     GridWidth,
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

	return blockSchema(BlockTypeMetric, properties, tableField, "field")
}

func formatProperties() map[string]Schema {
	return map[string]Schema{
		"format": stringEnum(
			schemaNumber,
			schemaInteger,
			"percent",
			"money",
			"date",
			"datetime",
			"duration",
			"text",
		),
		"decimals":   {schemaType: schemaInteger, schemaMinimum: 0},
		"prefix":     {schemaType: schemaString},
		"suffix":     {schemaType: schemaString},
		"scale":      {schemaType: schemaNumber},
		"currency":   stringEnum("RUB", "USD", "EUR"),
		"date_style": {schemaType: schemaString},
		"null_text":  {schemaType: schemaString},
	}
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
		"w":    {schemaConst: GridWidth},
	}, "text")
}

func dividerSchema() Schema {
	return blockSchema(
		BlockTypeDivider,
		map[string]Schema{"w": {schemaConst: GridWidth}},
	)
}
