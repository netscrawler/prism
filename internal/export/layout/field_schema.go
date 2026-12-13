package layout

import (
	"maps"
	"slices"
)

const (
	fieldName   = "field"
	colorName   = "color"
	actionField = "action"
	urlField    = "url"
)

func columnSchema() Schema {
	properties := formatProperties()
	maps.Copy(properties, map[string]Schema{
		fieldName:  fieldReference(),
		titleField: {schemaType: schemaString},
		"width":    {schemaType: schemaNumber, "exclusiveMinimum": 0},
		"align":    stringEnum("left", "center", "right"),
		"bar":      schemaRef("miniBar"),
	})

	return withFormatScale(objectSchema(properties, fieldName))
}

func sortSchema() Schema {
	return objectSchema(map[string]Schema{
		fieldName: fieldReference(),
		"desc":    {schemaType: schemaBoolean},
	}, fieldName)
}

func colorSchema() Schema {
	names := make([]string, len(Palette))

	for i, color := range Palette {
		names[i] = color.Name
	}

	return stringEnum(names...)
}

func conditionSchema() Schema {
	rule := objectSchema(map[string]Schema{
		"when":    fieldReference(),
		"target":  stringEnum("cell", "row"),
		"columns": arraySchema(fieldReference()),
		"style":   stringEnum(slices.Sorted(maps.Keys(StylePresets))...),
		"bg":      colorSchema(),
		"fg":      colorSchema(),
		"bold":    {schemaType: schemaBoolean},
		"italic":  {schemaType: schemaBoolean},
	}, "when", "target")
	scale := objectSchema(map[string]Schema{
		"scale": schemaRef("colorScale"),
	}, "scale")

	return Schema{schemaOneOf: []Schema{rule, scale}}
}

func colorScaleSchema() Schema {
	stops := arraySchema(colorSchema())

	stops["minItems"] = 2
	stops["maxItems"] = 3

	return objectSchema(map[string]Schema{
		fieldName: fieldReference(),
		"stops":   stops,
		"min":     {schemaType: schemaNumber},
		"max":     {schemaType: schemaNumber},
	}, fieldName, "stops")
}

func seriesSchema(combo bool) Schema {
	series := map[string]Schema{
		fieldName:  fieldReference(),
		titleField: {schemaType: schemaString},
		colorName:  colorSchema(),
	}
	required := []string{fieldName}

	if combo {
		series["as"] = stringEnum("bar", "line")
		series["axis"] = stringEnum("left", "right")

		required = append(required, "as", "axis")
	}

	return objectSchema(series, required...)
}

func sparkSchema() Schema {
	return objectSchema(map[string]Schema{
		tableField: fieldReference(),
		"x":        fieldReference(),
		"y":        fieldReference(),
	}, tableField, "x", "y")
}

func onClickSchema() Schema {
	return discriminatedUnion(actionField, map[string]Schema{
		"filter": objectSchema(map[string]Schema{
			actionField: {schemaConst: "filter"},
			"param":     fieldReference(),
			fieldName:   fieldReference(),
		}, actionField, "param", fieldName),
		"open_report": objectSchema(map[string]Schema{
			actionField: {schemaConst: "open_report"},
			"report":    fieldReference(),
			"params": {
				schemaType:                 schemaObject,
				schemaAdditionalProperties: fieldReference(),
			},
		}, actionField, "report", "params"),
		urlField: objectSchema(map[string]Schema{
			actionField: {schemaConst: urlField},
			urlField: {
				schemaType: schemaString,
				"pattern":  `^[Hh][Tt][Tt][Pp][Ss]?://[^\s/?#]+`,
			},
		}, actionField, urlField),
	})
}
