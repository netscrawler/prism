package dsl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"prism/internal/component"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type schema = map[string]any

const (
	schemaVersionKey = "schema_version"
	idKey            = "id"
	nodeKey          = "node"
	nameKey          = "name"
	notKey           = "not"
	tableKey         = "table"
	numberType       = "number"
	additionalKey    = "additionalProperties"

	// NodeIDPattern задаёт допустимые идентификаторы узлов отчёта.
	NodeIDPattern = `^[a-z0-9_]{1,64}$`

	schemaID       = "urn:prism:report-dsl-v2"
	nodeSchemaURL  = schemaID + "#/properties/nodes/items"
	reportOutput   = "snk.report"
	propertiesKey  = "properties"
	requiredKey    = "required"
	itemsKey       = "items"
	nodesKey       = "nodes"
	typeKey        = "type"
	constKey       = "const"
	defaultKey     = "default"
	enumKey        = "enum"
	patternKey     = "pattern"
	minLengthKey   = "minLength"
	minimumKey     = "minimum"
	maximumKey     = "maximum"
	booleanType    = "boolean"
	integerType    = "integer"
	stringType     = "string"
	objectType     = "object"
	arrayType      = "array"
	connectionKey  = "connection"
	componentKey   = "component"
	inputsKey      = "inputs"
	outputKey      = "output"
	oneOfKey       = "oneOf"
	controlChars   = `\x00-\x1f\x7f-\x9f`
	edgeWhitespace = controlChars + " \u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000"
)

var (
	reportComponents = component.All()
	reportSchema     = sync.OnceValues(
		func() ([]byte, *jsonschema.Schema) { return compileSchema(buildReportSchema(false)) },
	)
	branchSchema = sync.OnceValues(
		func() ([]byte, *jsonschema.Schema) { return compileSchema(buildReportSchema(true)) },
	)
)

// JSONSchema возвращает схему отчёта в формате JSON Schema 2020-12.
func JSONSchema() []byte {
	raw, _ := reportSchema()

	return bytes.Clone(raw)
}

func compileSchema(root schema) ([]byte, *jsonschema.Schema) {
	raw, err := json.Marshal(root)
	if err != nil {
		panic(fmt.Errorf("encode report schema: %w", err))
	}

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		panic(fmt.Errorf("decode report schema: %w", err))
	}

	compiler := jsonschema.NewCompiler()
	if addErr := compiler.AddResource(schemaID, doc); addErr != nil {
		panic(fmt.Errorf("register report schema: %w", addErr))
	}

	compiled, err := compiler.Compile(schemaID)
	if err != nil {
		panic(fmt.Errorf("compile report schema: %w", err))
	}

	return raw, compiled
}

func nodesSchema(components []component.Def) schema {
	variants := make([]schema, 0, len(components))
	for _, def := range components {
		variants = append(variants, buildNodeSchema(def))
	}

	return schema{
		typeKey: arrayType, itemsKey: schema{oneOfKey: variants},
	}
}

func buildReportSchema(branch bool) schema {
	nodes := nodesSchema(reportComponents)
	namePattern := `^[A-Za-z0-9_.-]{1,64}$`

	if branch {
		namePattern = `^[A-Za-z0-9_.-]{0,64}$`
	} else {
		nodes["contains"] = schema{
			propertiesKey: schema{
				componentKey: schema{constKey: reportOutput},
			},
			requiredKey: []string{componentKey},
		}
	}

	root := objectSchema(schema{
		schemaVersionKey: schema{typeKey: integerType, constKey: Version},
		nameKey: schema{
			typeKey:    stringType,
			patternKey: namePattern,
		},
		"title":       schema{typeKey: stringType, minLengthKey: 1},
		"active":      schema{typeKey: booleanType, defaultKey: false},
		"evaluation":  schema{typeKey: stringType, minLengthKey: 1},
		"dedup":       schema{typeKey: booleanType, defaultKey: false},
		"uses_period": schema{typeKey: booleanType, defaultKey: true},
		"default_period": schema{
			typeKey:    stringType,
			enumKey:    models.PeriodPresets(),
			defaultKey: defaultPeriod,
		},
		"history": objectSchema(schema{
			"days": schema{
				typeKey:    integerType,
				minimumKey: 1,
				maximumKey: maxHistoryDays,
				defaultKey: defaultHistoryDays,
			},
			"max_versions": schema{
				typeKey:    integerType,
				minimumKey: 1,
				maximumKey: maxHistoryVersions,
				defaultKey: defaultHistoryMaxVersions,
			},
		}),
		"live": objectSchema(schema{
			"enabled": schema{typeKey: booleanType, defaultKey: false},
			"cache_ttl_minutes": schema{
				typeKey:    integerType,
				minimumKey: 1,
				maximumKey: maxLiveCacheTTL,
				defaultKey: defaultLiveCacheTTL,
			},
		}),
		"parameters": schema{typeKey: arrayType, itemsKey: parameterSchema()},
		nodesKey:     nodes,
		"recipients": referencesSchema(resourceNameSchema()),
		"crons":      referencesSchema(resourceNameSchema()),
		"x-ui":       schema{typeKey: objectType},
	}, schemaVersionKey, nameKey, "title", "evaluation", nodesKey)

	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["$id"] = schemaID

	return root
}

func parameterSchema() schema {
	bound := schema{typeKey: []string{stringType, numberType}}
	optionsFrom := objectSchema(schema{
		nodeKey:  schema{typeKey: stringType, patternKey: NodeIDPattern},
		tableKey: schema{typeKey: stringType, minLengthKey: 1},
		"field":  schema{typeKey: stringType, minLengthKey: 1},
	}, nodeKey, "field")

	return objectSchema(schema{
		nameKey: schema{
			typeKey:    stringType,
			patternKey: `^[a-z][a-z0-9_]{0,63}$`,
		},
		"title":       schema{typeKey: stringType},
		"description": schema{typeKey: stringType},
		typeKey: schema{
			typeKey: stringType,
			enumKey: []params.Type{
				params.TypeString, params.TypeInteger, params.TypeNumber,
				params.TypeBoolean, params.TypeDate, params.TypeDateTime,
			},
		},
		requiredKey: schema{typeKey: booleanType},
		defaultKey: schema{
			typeKey: []string{stringType, numberType, booleanType},
		},
		enumKey: schema{
			typeKey:  arrayType,
			itemsKey: schema{typeKey: []string{stringType, integerType}},
		},
		"options_from": optionsFrom,
		minimumKey:     bound,
		maximumKey:     bound,
		patternKey:     schema{typeKey: stringType},
	}, nameKey, typeKey)
}

func buildNodeSchema(def component.Def) schema {
	id := schema{typeKey: stringType, patternKey: NodeIDPattern}
	inputs := referencesSchema(id)

	inputs["minItems"] = def.Inputs.Min

	if def.Inputs.Max >= 0 {
		inputs["maxItems"] = def.Inputs.Max
	}

	properties := schema{
		idKey:        id,
		componentKey: schema{constKey: def.Name},
		inputsKey:    inputs,
		outputKey: schema{
			typeKey:      stringType,
			minLengthKey: 1,
			"maxLength":  128,
			notKey:       schema{patternKey: "[" + controlChars + "]"},
		},
		propertiesKey: def.Schema(),
	}
	required := []string{idKey, componentKey, propertiesKey}

	if def.Inputs.Min > 0 {
		required = append(required, inputsKey)
	}

	if def.Connection.Required || def.Connection.Optional {
		conn := resourceNameSchema()
		if def.Connection.Default != "" {
			conn[defaultKey] = def.Connection.Default
		}

		properties[connectionKey] = conn
	}

	if def.Connection.Required {
		required = append(required, connectionKey)
	}

	node := objectSchema(properties, required...)
	if inline := def.Connection.InlineProperty; inline != "" {
		node[oneOfKey] = []schema{
			{requiredKey: []string{connectionKey}},
			{
				propertiesKey: schema{
					propertiesKey: schema{requiredKey: []string{inline}},
				},
				requiredKey: []string{propertiesKey},
			},
		}
	}

	return node
}

func objectSchema(properties schema, required ...string) schema {
	object := schema{
		typeKey:       objectType,
		propertiesKey: properties,
		additionalKey: false,
	}
	if len(required) > 0 {
		object[requiredKey] = required
	}

	return object
}

func referencesSchema(items schema) schema {
	return schema{typeKey: arrayType, itemsKey: items, "uniqueItems": true}
}

func resourceNameSchema() schema {
	return schema{
		typeKey:      stringType,
		minLengthKey: 1,
		"maxLength":  128,
		notKey: schema{
			patternKey: "[" + controlChars + "]|^[" + edgeWhitespace + "]|[" + edgeWhitespace + "]$",
		},
	}
}
