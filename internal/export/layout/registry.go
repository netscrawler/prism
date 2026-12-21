package layout

import (
	"fmt"
	"maps"
	"slices"
)

const (
	// GridWidth задаёт число колонок в строке layout.
	GridWidth = 12

	schemaType    = "type"
	schemaConst   = "const"
	schemaString  = "string"
	schemaInteger = "integer"
	schemaNumber  = "number"
	schemaMinimum = "minimum"
	schemaMaximum = "maximum"
)

// Schema описывает фрагмент JSON Schema.
type Schema map[string]any

// Field описывает свойство графика и его обязательность.
type Field struct {
	Name     string
	Schema   Schema
	Required bool
}

// BlockDef описывает схему блока и форматы, в которых он выводится.
type BlockDef struct {
	Type    BlockType
	Schema  func() Schema
	Formats map[Format]bool
}

// ChartDef описывает поля вида графика и поддержку нативной диаграммы Excel.
type ChartDef struct {
	Kind         ChartKind
	Fields       []Field
	Alternatives [][]Field
	Native       bool
}

var (
	blockDefs = make(map[BlockType]BlockDef)
	chartDefs = make(map[ChartKind]ChartDef)
)

// Register регистрирует блок при инициализации пакета.
func Register(def BlockDef) {
	if _, exists := blockDefs[def.Type]; exists {
		panic(fmt.Sprintf("layout block %q already registered", def.Type))
	}

	blockDefs[def.Type] = def
}

// RegisterChart регистрирует вид графика при инициализации пакета.
func RegisterChart(def ChartDef) {
	if _, exists := chartDefs[def.Kind]; exists {
		panic(fmt.Sprintf("chart kind %q already registered", def.Kind))
	}

	chartDefs[def.Kind] = def
}

// BlockFormats перечисляет поддерживаемые форматы для каждого вида блока.
func BlockFormats() map[BlockType][]Format {
	formats := make(map[BlockType][]Format, len(blockDefs))
	for kind, def := range blockDefs {
		supported := make([]Format, 0, len(def.Formats))
		for format, enabled := range def.Formats {
			if enabled {
				supported = append(supported, format)
			}
		}

		slices.Sort(supported)

		formats[kind] = supported
	}

	return formats
}

// BlockDefinition находит описание блока.
func BlockDefinition(kind BlockType) (BlockDef, bool) {
	def, found := blockDefs[kind]

	def.Formats = maps.Clone(def.Formats)

	return def, found
}

// ChartDefinition находит описание графика.
func ChartDefinition(kind ChartKind) (ChartDef, bool) {
	def, found := chartDefs[kind]

	return def, found
}

func schemaRef(name string) Schema {
	return Schema{"$ref": "#/$defs/" + name}
}

func stringEnum(values ...string) Schema {
	return Schema{schemaType: schemaString, "enum": values}
}

func fieldReference() Schema {
	return Schema{schemaType: schemaString, "minLength": 1}
}

func arraySchema(items Schema) Schema {
	return Schema{schemaType: "array", "items": items}
}

func objectSchema(properties map[string]Schema, required ...string) Schema {
	schema := Schema{
		schemaType:                 "object",
		"properties":               properties,
		schemaAdditionalProperties: false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}

	return schema
}
