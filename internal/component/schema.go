package component

import (
	"encoding/json"
	"io/fs"
	"math"
	"regexp"
	"strings"
	"time"

	"prism/internal/collector/httpcoll"
	"prism/internal/collector/zabbix"
	"prism/internal/connection"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

const (
	// MaxDateBinCount ограничивает длительность даже в днях диапазоном микросекунд DuckDB.
	MaxDateBinCount = 100_000_000

	// MaxRoundDecimals ограничивает число разрядов по обе стороны запятой.
	MaxRoundDecimals = 18

	numericBucket = "xf.num.bucketize"
	numericLog    = "xf.num.log"
	numericMod    = "xf.num.mod"
	numericPower  = "xf.num.power"
	numericRound  = "xf.num.round"
	dateEpoch     = "xf.dt.epoch"
	dateBin       = "xf.dt.bin"
	dateAdd       = "xf.dt.add"
	dateTrunc     = "xf.dt.trunc"
	dateZone      = "xf.dt.tz"
	dateDiff      = "xf.dt.diff"
	regexReplace  = "xf.regex"
	regexExtract  = "xf.regex.extract"
	groupWindow   = "xf.aggwin"
	valuesKey     = "values"
	funcKey       = "func"
	sumFunc       = "sum"
	last          = "last"
	equalOp       = "eq"
	opKey         = "op"
	propertiesKey = "properties"
	schemaDefault = "default"
	cardUUID      = "card_uuid"
	tableKey      = "table"
	leftKey       = "left"
	rightKey      = "right"
	joinKeysKey   = "keys"
	columnKey     = "column"
	outputColKey  = "output_column"
	fieldsKey     = "fields"
	columnsKey    = "columns"
	orderByKey    = "order_by"
	groupByKey    = "group_by"
	countKey      = "count"
	fail          = "fail"
	query         = "query"
	params        = "params"
	sql           = "sql"
	options       = "options"
	script        = "script"
	scriptName    = "script_name"
	name          = "name"
	schemaType    = "type"
	schemaString  = "string"
	schemaObject  = "object"
	requiredKey   = "required"
	schemaEnum    = "enum"
	schemaMinimum = "minimum"
	schemaMaximum = "maximum"
	schemaExtra   = "additionalProperties"
	schemaInteger = "integer"
	schemaBoolean = "boolean"
	schemaNumber  = "number"
	schemaPattern = "pattern"
	schemaNot     = "not"
)

func object(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		schemaType:    schemaObject,
		schemaExtra:   false,
		propertiesKey: properties,
	}
	if len(required) > 0 {
		schema[requiredKey] = required
	}

	return schema
}

func nonEmptyString() map[string]any {
	return map[string]any{schemaType: schemaString, "minLength": 1}
}

func stringsObject() map[string]any {
	return map[string]any{
		schemaType:  schemaObject,
		schemaExtra: map[string]any{schemaType: schemaString},
	}
}

func datasetSchema() map[string]any {
	return object(map[string]any{
		"dataset_id": map[string]any{
			schemaType:    schemaString,
			schemaPattern: `^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`,
			schemaNot: map[string]any{
				"const": "00000000-0000-0000-0000-000000000000",
			},
		},
		tableKey:  nonEmptyString(),
		"version": map[string]any{schemaType: schemaInteger, schemaMinimum: 1},
		"references": map[string]any{
			schemaType:  schemaObject,
			schemaExtra: nonEmptyString(),
		},
		"constants": map[string]any{
			schemaType: schemaObject,
			schemaExtra: map[string]any{
				schemaType: []string{schemaString, schemaNumber, schemaBoolean},
			},
		},
	}, "dataset_id", tableKey)
}

func cardSchema() map[string]any {
	return object(
		map[string]any{cardUUID: nonEmptyString(), params: stringsObject()},
		cardUUID,
	)
}

func querySchema() map[string]any {
	return object(
		map[string]any{query: nonEmptyString(), params: stringsObject()},
		query,
	)
}

func grafanaSchema() map[string]any {
	return object(map[string]any{
		query: map[string]any{
			schemaEnum: []string{"active", "rules", "history"},
		},
		params: stringsObject(),
	}, query)
}

func httpSchema() map[string]any {
	return object(map[string]any{
		cardUUID: map[string]any{
			schemaType:    schemaString,
			schemaPattern: `^[Hh][Tt][Tt][Pp][Ss]?://[^/?#@\s]+([/?#]|$)`,
		},
		query:    map[string]any{schemaType: schemaString},
		params:   stringsObject(),
		options:  httpOptionsSchema(),
		"secret": nonEmptyString(),
	})
}

func httpOptionsSchema() map[string]any {
	return object(map[string]any{
		"headers": stringsObject(),
		"format": map[string]any{
			schemaEnum: []string{
				"",
				"json",
				"ndjson",
				"csv",
				"xml",
				"xlsx",
				"yaml",
				"text",
			},
		},
		"root":      map[string]any{schemaType: schemaString},
		"delimiter": map[string]any{schemaType: schemaString, "maxLength": 1},
		"sheet":     map[string]any{schemaType: schemaString},
		"auth": map[string]any{
			schemaEnum: []string{"", "bearer", "basic", "header"},
		},
		"auth_header": map[string]any{schemaType: schemaString},
		"timeout":     map[string]any{schemaType: schemaString},
	})
}

func validateHTTP(properties []byte, _ []string) []layout.FieldError {
	var props struct {
		CardUUID string          `json:"card_uuid"`
		Options  json.RawMessage `json:"options"`
	}

	if err := json.Unmarshal(properties, &props); err != nil {
		return []layout.FieldError{
			{
				Code:    "invalid_properties",
				Message: "Некорректные свойства HTTP-источника.",
			},
		}
	}

	var issues []layout.FieldError

	if props.CardUUID != "" {
		u, err := connection.ParseHTTPURL(props.CardUUID)
		if err != nil || u.Hostname() == "" || u.User != nil {
			issues = append(issues, layout.FieldError{
				Path:    "/card_uuid",
				Code:    "invalid_url",
				Message: "Укажите полный HTTP(S)-URL без учётных данных.",
			})
		}
	}

	if path, err := httpcoll.ValidateOptions(props.Options); err != nil {
		message := "Некорректные настройки HTTP-источника."
		if path == "/timeout" {
			message = "Укажите положительный тайм-аут."
		} else if strings.HasPrefix(path, "/headers/") {
			message = "Имя заголовка повторяется без учёта регистра."
		}

		issues = append(issues, layout.FieldError{
			Path:    "/options" + path,
			Code:    "invalid_options",
			Message: message,
		})
	}

	return issues
}

func uniqueFields() map[string]any {
	fields := array(nonEmptyString())

	fields["uniqueItems"] = true

	return fields
}

func requiredFields() map[string]any {
	fields := uniqueFields()

	fields["minItems"] = 1

	return fields
}

func fieldListSchema() map[string]any {
	return object(
		map[string]any{tableKey: nonEmptyString(), fieldsKey: requiredFields()},
		tableKey,
		fieldsKey,
	)
}

func distinctSchema() map[string]any {
	fields := uniqueFields()

	schema := object(map[string]any{
		tableKey:   nonEmptyString(),
		columnsKey: fields,
		orderByKey: fields,
	}, tableKey)

	schema["if"] = map[string]any{
		propertiesKey: map[string]any{
			columnsKey: map[string]any{"maxItems": 0},
		},
	}
	schema["then"] = map[string]any{
		propertiesKey: map[string]any{
			orderByKey: map[string]any{"maxItems": 0},
		},
	}

	return schema
}

func sortKeys() map[string]any {
	return array(object(map[string]any{
		columnKey: nonEmptyString(),
		"direction": map[string]any{
			schemaEnum:    []string{"asc", "desc"},
			schemaDefault: "asc",
		},
		"nulls": map[string]any{
			schemaEnum:    []string{"first", last},
			schemaDefault: last,
		},
	}, columnKey))
}

func requiredSortKeys() map[string]any {
	keys := sortKeys()

	keys["minItems"] = 1

	return keys
}

func sortSchema() map[string]any {
	return object(map[string]any{
		tableKey:   nonEmptyString(),
		orderByKey: requiredSortKeys(),
	}, tableKey, orderByKey)
}

func rowInteger(initial int) map[string]any {
	return map[string]any{
		schemaType:    schemaInteger,
		schemaMinimum: 0,
		schemaMaximum: math.MaxInt32,
		schemaDefault: initial,
	}
}

func sliceSchema() map[string]any {
	return object(map[string]any{
		tableKey:   nonEmptyString(),
		orderByKey: sortKeys(),
		countKey:   rowInteger(100),
	}, tableKey, countKey)
}

func rankFilterSchema() map[string]any {
	count := rowInteger(10)

	count[schemaMinimum] = 1

	return object(map[string]any{
		tableKey:   nonEmptyString(),
		groupByKey: uniqueFields(),
		orderByKey: requiredSortKeys(),
		countKey:   count,
	}, tableKey, orderByKey, countKey)
}

func fillSchema() map[string]any {
	return object(map[string]any{
		tableKey:   nonEmptyString(),
		columnKey:  nonEmptyString(),
		groupByKey: uniqueFields(),
		orderByKey: requiredSortKeys(),
	}, tableKey, columnKey, orderByKey)
}

func fillConstantSchema() map[string]any {
	return object(map[string]any{
		tableKey:  nonEmptyString(),
		columnKey: nonEmptyString(),
		"value":   map[string]any{schemaType: schemaString},
	}, tableKey, columnKey, "value")
}

func sampleSchema() map[string]any {
	return object(map[string]any{
		tableKey: nonEmptyString(),
		countKey: rowInteger(100),
		"seed":   rowInteger(0),
	}, tableKey, countKey)
}

func countSchema() map[string]any {
	return object(map[string]any{tableKey: nonEmptyString()}, tableKey)
}

func groupBySchema(subtotals bool) map[string]any {
	columnFuncs := []string{
		"count_distinct", "approx_count_distinct", sumFunc, "avg",
		"min", "max", "first", last, "array_agg",
	}
	metric := object(map[string]any{
		funcKey: map[string]any{
			schemaEnum: append([]string{"count"}, columnFuncs...),
		},
		columnKey: nonEmptyString(),
		"output":  nonEmptyString(),
	}, funcKey, "output")

	metric["if"] = map[string]any{
		requiredKey: []string{funcKey},
		propertiesKey: map[string]any{
			funcKey: map[string]any{schemaEnum: columnFuncs},
		},
	}
	metric["then"] = map[string]any{requiredKey: []string{columnKey}}

	aggregations := array(metric)

	aggregations["minItems"] = 1

	keys := uniqueFields()
	required := []string{tableKey, "aggregations"}

	if subtotals {
		keys["minItems"] = 1
		keys["maxItems"] = 6

		required = append(required, groupByKey)
	}

	return object(map[string]any{
		tableKey:       nonEmptyString(),
		groupByKey:     keys,
		"aggregations": aggregations,
	}, required...)
}

func windowSchema(name string) map[string]any {
	required := []string{tableKey, outputColKey}
	props := map[string]any{
		tableKey:     nonEmptyString(),
		outputColKey: nonEmptyString(),
		groupByKey:   uniqueFields(),
	}
	add := func(key string, schema map[string]any) {
		props[key] = schema
		required = append(required, key)
	}

	if name == groupWindow {
		props[orderByKey] = sortKeys()
	} else {
		add(orderByKey, requiredSortKeys())
	}

	switch name {
	case groupWindow, "xf.cumulative":
		add(columnKey, nonEmptyString())
		add(funcKey, map[string]any{
			schemaEnum:    []string{sumFunc, "avg", "count", "min", "max"},
			schemaDefault: sumFunc,
		})

	case "xf.first", "xf.last":
		add(columnKey, nonEmptyString())
	case "xf.lead", "xf.lag":
		add(columnKey, nonEmptyString())

		offset := rowInteger(1)

		offset[schemaMaximum] = 100000
		add("offset", offset)

	case "xf.ntile":
		buckets := rowInteger(4)

		buckets[schemaMinimum] = 1
		buckets[schemaMaximum] = 100000
		add("buckets", buckets)
	}

	return object(props, required...)
}

func literalTextSchema(minimum int) map[string]any {
	return map[string]any{
		schemaType:    schemaString,
		"minLength":   minimum,
		"maxLength":   1024,
		schemaPattern: `^[^\x00]*$`,
	}
}

// DateTimeFormats перечисляет форматы xf.dt.parse и xf.dt.format. Первый используется по умолчанию.
func DateTimeFormats() []string {
	return []string{
		"%Y-%m-%d", "%d.%m.%Y", "%d/%m/%Y",
		"%Y-%m-%d %H:%M:%S", "%Y-%m-%dT%H:%M:%S%z", "%Y-%m-%d %H:%M:%S%z",
	}
}

// DateBinUnits перечисляет единицы интервала, начиная с единицы по умолчанию.
func DateBinUnits() []string {
	return []string{"minute", "second", "hour", "day"}
}

// DateIntervalUnits перечисляет единицы сдвига даты, начиная с единицы по умолчанию.
func DateIntervalUnits() []string {
	return []string{
		"day",
		"year",
		"quarter",
		"month",
		"week",
		"hour",
		"minute",
		"second",
	}
}

// DateTimeUnits перечисляет единицы для xf.dt.extract, xf.dt.diff и xf.dt.trunc. Первая используется по умолчанию.
func DateTimeUnits() []string {
	return append(
		DateIntervalUnits(),
		"dayofweek",
		"isodow",
		"dayofyear",
		"epoch",
	)
}

var (
	divisorPattern = regexp.MustCompile(`^[+-]?\d+(\.\d+)?$`)
	// При подсчёте 39-й цифры пропускаем десятичную точку.
	invalidDivisor = regexp.MustCompile(`^[+-]?0+(\.0+)?$|(\d\.?){39}`)
)

// ValidLogBase проверяет основание после преобразования в DOUBLE.
func ValidLogBase(base float64) bool {
	return base > 0 && base != 1 && !math.IsInf(base, 1)
}

// ValidDivisor проверяет делитель по тем же правилам, что и схема компонента.
func ValidDivisor(value string) bool {
	return len(value) <= 40 && divisorPattern.MatchString(value) &&
		!invalidDivisor.MatchString(value)
}

// ValidTimeZone проверяет имя зоны IANA без системных путей и локальных настроек.
func ValidTimeZone(name string) bool {
	if !fs.ValidPath(name) || name == "Local" || name == "localtime" ||
		name == "posixrules" ||
		strings.HasPrefix(name, "posix/") ||
		strings.HasPrefix(name, "right/") {
		return false
	}

	_, err := time.LoadLocation(name)

	return err == nil
}

func stringChoice(values ...string) map[string]any {
	return map[string]any{
		schemaType:    schemaString,
		schemaEnum:    values,
		schemaDefault: values[0],
	}
}

func numericTransformSchema(name string, props map[string]any) map[string]any {
	switch name {
	case numericBucket:
		props["low"] = map[string]any{schemaType: schemaNumber}
		props["high"] = map[string]any{schemaType: schemaNumber}
		props["buckets"] = map[string]any{
			schemaType:    schemaInteger,
			schemaMinimum: 1,
			schemaMaximum: maxBuckets,
		}
		props[boundsKey] = nonEmptyString()
		props["labels"] = nonEmptyString()

	case numericPower:
		props["exponent"] = map[string]any{schemaType: schemaNumber}

	case numericLog:
		props["base"] = map[string]any{
			schemaType:         schemaNumber,
			"exclusiveMinimum": 0,
			schemaNot:          map[string]any{"const": 1},
		}

	case numericMod:
		props["divisor"] = map[string]any{
			schemaType:    schemaString,
			schemaPattern: divisorPattern.String(),
			schemaNot: map[string]any{
				schemaPattern: invalidDivisor.String(),
			},
		}
		props["on_precision_loss"] = stringChoice("stop", "round")

		return object(props, tableKey, columnKey, "divisor")

	case numericRound:
		decimals := rowInteger(0)

		decimals[schemaMinimum] = -MaxRoundDecimals
		decimals[schemaMaximum] = MaxRoundDecimals
		props["decimals"] = decimals
	}

	return object(props, tableKey, columnKey)
}

func stringTransformSchema(name string) map[string]any {
	props := map[string]any{
		tableKey:     nonEmptyString(),
		columnKey:    nonEmptyString(),
		outputColKey: nonEmptyString(),
	}
	switch name {
	case numericBucket, numericLog, numericMod, numericPower, numericRound:
		return numericTransformSchema(name, props)

	case dateEpoch:
		props["mode"] = stringChoice("to", "from")

	case dateZone:
		props["timezone"] = nonEmptyString()

		return object(props, tableKey, columnKey, "timezone")

	case "xf.dt.extract", dateDiff, dateAdd, dateTrunc, dateBin:
		units := DateTimeUnits()

		switch name {
		case dateBin:
			units = DateBinUnits()

			count := rowInteger(5)

			count[schemaMinimum] = 1
			count[schemaMaximum] = MaxDateBinCount
			props[countKey] = count

		case dateAdd:
			units = DateIntervalUnits()

			amount := rowInteger(1)

			amount[schemaMinimum] = -math.MaxInt32
			props["amount"] = amount
		}

		props["unit"] = stringChoice(units...)

		if name == dateDiff {
			delete(props, columnKey)

			props["start_column"] = nonEmptyString()
			props["end_column"] = nonEmptyString()

			output := nonEmptyString()

			output[schemaDefault] = "date_diff"
			props[outputColKey] = output

			return object(props, tableKey, "start_column", "end_column")
		}

	case "xf.dt.parse", "xf.dt.format":
		props["format"] = stringChoice(DateTimeFormats()...)

	case "xf.text.tocolumns":
		delete(props, outputColKey)

		props["delimiter"] = literalTextSchema(1)
		props["output_columns"] = literalTextSchema(1)
		props["drop_source"] = map[string]any{
			schemaType:    schemaBoolean,
			schemaDefault: false,
		}

		return object(props, tableKey, columnKey, "delimiter", "output_columns")

	case "xf.split":
		props["separator"] = map[string]any{schemaType: schemaString}
	case "xf.regex.match", regexExtract, regexReplace:
		props["pattern"] = literalTextSchema(1)
		switch name {
		case regexReplace:
			props["replacement"] = literalTextSchema(0)
		case regexExtract:
			index := rowInteger(0)

			index[schemaMaximum] = 9
			props["group_index"] = index
			props["group_names"] = literalTextSchema(1)
		}

		return object(props, tableKey, columnKey, "pattern")

	case "xf.text.replace":
		props["search"] = literalTextSchema(1)
		props["replacement"] = literalTextSchema(0)

		return object(props, tableKey, columnKey, "search")

	case "xf.text.match":
		props["needle"] = literalTextSchema(1)
		props["mode"] = stringChoice("contains", "starts_with", "ends_with")

		return object(props, tableKey, columnKey, "needle")

	case "xf.text.repeat":
		count := rowInteger(2)

		count[schemaMaximum] = 1_048_576
		props[countKey] = count

	case "xf.text.padding":
		length := rowInteger(10)

		length[schemaMinimum] = 1
		length[schemaMaximum] = 1024
		props["length"] = length
		props["fill"] = literalTextSchema(0)
		props["side"] = map[string]any{
			schemaType:    schemaString,
			schemaEnum:    []string{leftKey, rightKey},
			schemaDefault: leftKey,
		}

		return object(props, tableKey, columnKey, "length")

	case "xf.text.base64":
		props["mode"] = map[string]any{
			schemaType:    schemaString,
			schemaEnum:    []string{"encode", "decode"},
			schemaDefault: "encode",
		}

	case "xf.text.similarity":
		delete(props, columnKey)

		props["left_column"] = nonEmptyString()
		props["right_column"] = nonEmptyString()
		props["algorithm"] = map[string]any{
			schemaType: schemaString,
			schemaEnum: []string{
				"levenshtein",
				"damerau_levenshtein",
				"jaccard",
				"jaro_winkler",
			},
			schemaDefault: "levenshtein",
		}

		return object(props, tableKey, "left_column", "right_column")

	case "xf.url.parse":
		props["kind"] = map[string]any{
			schemaType: schemaString,
			schemaEnum: []string{
				"scheme",
				"host",
				"port",
				"path",
				"query",
				"fragment",
			},
			schemaDefault: "host",
		}

	case "xf.hash":
		props["algorithm"] = map[string]any{
			schemaType:    schemaString,
			schemaEnum:    []string{"md5", "sha1", "sha256", "hash"},
			schemaDefault: "md5",
		}

	case "xf.format":
		props["pattern"] = map[string]any{schemaType: schemaString}
	case "xf.concat":
		props["suffix"] = map[string]any{schemaType: schemaString}
	case "xf.case":
		props["mode"] = map[string]any{
			schemaType:    schemaString,
			schemaEnum:    []string{"upper", "lower", "title"},
			schemaDefault: "upper",
		}

	case "xf.length":
		props["unit"] = map[string]any{
			schemaType:    schemaString,
			schemaEnum:    []string{"characters", "bytes"},
			schemaDefault: "characters",
		}

	case "xf.substring":
		start := rowInteger(1)

		start[schemaMinimum] = 1
		props["start"] = start
		props["length"] = map[string]any{
			schemaType:    schemaInteger,
			schemaMinimum: -math.MaxInt32,
			schemaMaximum: math.MaxInt32,
		}
	}

	return object(props, tableKey, columnKey)
}

func sessionizeSchema() map[string]any {
	session, seq := nonEmptyString(), nonEmptyString()

	session[schemaDefault] = "session_id"
	seq[schemaDefault] = "session_seq"

	return object(map[string]any{
		tableKey:      nonEmptyString(),
		"time_column": nonEmptyString(),
		groupByKey:    uniqueFields(),
		"gap": map[string]any{
			schemaType: schemaNumber, "exclusiveMinimum": 0, schemaDefault: 30,
		},
		"gap_unit": map[string]any{
			schemaEnum:    []string{"seconds", "minutes", "hours"},
			schemaDefault: "minutes",
		},
		"session_column": session,
		"emit_seq": map[string]any{
			schemaType:    schemaBoolean,
			schemaDefault: true,
		},
		"seq_column": seq,
	}, tableKey, "time_column", "gap")
}

func approxQuantileSchema() map[string]any {
	return object(map[string]any{
		tableKey:     nonEmptyString(),
		columnKey:    nonEmptyString(),
		outputColKey: nonEmptyString(),
		groupByKey:   uniqueFields(),
		"quantile": map[string]any{
			schemaType:    schemaNumber,
			schemaMinimum: 0,
			schemaMaximum: 1,
			schemaDefault: 0.5,
		},
	}, tableKey, columnKey, "quantile", outputColKey)
}

func setOperationSchema() map[string]any {
	tables := array(nonEmptyString())

	tables["minItems"] = 2
	tables["maxItems"] = 3
	tables["uniqueItems"] = true

	return object(map[string]any{
		"tables": tables,
		"match_by": map[string]any{
			schemaEnum:    []string{name, "position"},
			schemaDefault: name,
		},
	}, "tables")
}

func joinKeys() map[string]any {
	keys := array(object(map[string]any{
		leftKey: nonEmptyString(), rightKey: nonEmptyString(),
	}, leftKey, rightKey))

	keys["minItems"] = 1

	return keys
}

func mapSchema() map[string]any {
	lookups := array(object(map[string]any{
		tableKey:    nonEmptyString(),
		joinKeysKey: joinKeys(),
		"join_type": map[string]any{
			schemaEnum:    []string{leftKey, "inner"},
			schemaDefault: leftKey,
		},
	}, tableKey, joinKeysKey))
	fields := array(object(map[string]any{
		tableKey: nonEmptyString(),
		"field":  nonEmptyString(),
		name:     nonEmptyString(),
	}, tableKey, "field", name))

	lookups["maxItems"] = 3
	fields["minItems"] = 1

	return object(map[string]any{
		"main_table": nonEmptyString(),
		"lookups":    lookups,
		fieldsKey:    fields,
	}, "main_table", fieldsKey)
}

func joinSchema(name string) map[string]any {
	props := map[string]any{
		"left_table":  nonEmptyString(),
		"right_table": nonEmptyString(),
	}
	required := []string{"left_table", "right_table"}

	if name != "xf.join.cross" {
		props[joinKeysKey] = joinKeys()
		required = append(required, joinKeysKey)
	}

	if name == "xf.join" {
		props["join_type"] = map[string]any{
			schemaEnum: []string{"inner", "left", "right", "full"},
		}

		required = append(required, "join_type")
	}

	return object(props, required...)
}

func renameSchema() map[string]any {
	mapping := array(object(map[string]any{
		"from": nonEmptyString(),
		"to":   nonEmptyString(),
	}, "from", "to"))

	mapping["minItems"] = 1

	return object(
		map[string]any{tableKey: nonEmptyString(), "mapping": mapping},
		tableKey,
		"mapping",
	)
}

func fieldTypeSchema() map[string]any {
	return map[string]any{schemaEnum: []string{
		"string", "int32", "int64", "float32", "float64",
		"bool", "date", "timestamp", "decimal", "json",
	}}
}

func fieldProperties() map[string]any {
	return map[string]any{
		columnKey:     nonEmptyString(),
		"target_type": fieldTypeSchema(),
		"rounding": map[string]any{schemaEnum: []string{
			"half_away", "half_even", "trunc", "floor", "ceil",
		}},
		"on_error": map[string]any{schemaEnum: []string{"null", fail}},
	}
}

func castSchema() map[string]any {
	rule := fieldProperties()

	rule["format"] = nonEmptyString()

	casts := array(object(rule, columnKey, "target_type"))

	casts["minItems"] = 1

	return object(map[string]any{
		tableKey:   nonEmptyString(),
		"casts":    casts,
		"on_error": rule["on_error"],
	}, tableKey, "casts")
}

func operands() []map[string]any {
	return []map[string]any{
		object(map[string]any{columnKey: nonEmptyString()}, columnKey),
		object(map[string]any{
			schemaType: fieldTypeSchema(),
			"value":    map[string]any{schemaType: schemaString},
		}, schemaType, "value"),
	}
}

func addColumnSchema() map[string]any {
	ref := map[string]any{"$ref": "#/$defs/expression"}
	operation := object(map[string]any{
		opKey: map[string]any{
			schemaEnum: []string{"add", "sub", "mul", "div", "concat"},
		},
		leftKey:  ref,
		rightKey: ref,
	}, opKey, leftKey, rightKey)

	props := fieldProperties()

	props[tableKey] = nonEmptyString()
	props["expression"] = ref

	schema := object(props, tableKey, columnKey, "target_type", "expression")

	schema["$id"] = "urn:prism:xf.addcol"
	schema["$defs"] = map[string]any{
		"expression": map[string]any{"oneOf": append(operands(), operation)},
	}

	return schema
}

func coalesceSchema() map[string]any {
	values := array(map[string]any{"oneOf": operands()})

	values["minItems"] = 1
	values["maxItems"] = 32

	props := fieldProperties()

	props[tableKey] = nonEmptyString()
	props[valuesKey] = values

	return object(props, tableKey, columnKey, "target_type", valuesKey)
}

func generatedColumnSchema(name string) map[string]any {
	column := nonEmptyString()

	column[schemaDefault] = name

	return object(map[string]any{
		tableKey:  nonEmptyString(),
		columnKey: column,
	}, tableKey, columnKey)
}

func surrogateKeySchema() map[string]any {
	const defaultMode = "hash"

	column := nonEmptyString()

	column[schemaDefault] = "surrogate_key"

	return object(map[string]any{
		tableKey:  nonEmptyString(),
		columnKey: column,
		fieldsKey: requiredFields(),
		"mode": map[string]any{
			schemaEnum:    []string{defaultMode, "sequence"},
			schemaDefault: defaultMode,
		},
	}, tableKey, columnKey, fieldsKey)
}

func compareSchema() map[string]any {
	return object(map[string]any{
		tableKey: nonEmptyString(),
		leftKey:  nonEmptyString(),
		opKey: map[string]any{
			schemaEnum:    []string{equalOp, "neq", "lt", "le", "gt", "ge"},
			schemaDefault: equalOp,
		},
		rightKey:  nonEmptyString(),
		columnKey: nonEmptyString(),
	}, tableKey, leftKey, rightKey, columnKey)
}

func filterSchema() map[string]any {
	groups := []struct {
		ops      []string
		min, max int
	}{
		{
			[]string{
				equalOp,
				"neq",
				"gt",
				"ge",
				"lt",
				"le",
				"like",
				"not_like",
				"starts_with",
				"ends_with",
				"contains",
			},
			1,
			1,
		},
		{[]string{"between"}, 2, 2},
		{[]string{"in", "not_in"}, 1, -1},
		{[]string{"is_null", "is_not_null"}, 0, 0},
	}

	var operators []string

	rules := make([]map[string]any, 0, len(groups))

	for _, group := range groups {
		operators = append(operators, group.ops...)

		limits := map[string]any{"minItems": group.min}

		if group.max >= 0 {
			limits["maxItems"] = group.max
		}

		then := map[string]any{propertiesKey: map[string]any{valuesKey: limits}}
		if group.min > 0 {
			then[requiredKey] = []string{valuesKey}
		}

		rules = append(rules, map[string]any{
			"if": map[string]any{
				requiredKey: []string{opKey},
				propertiesKey: map[string]any{
					opKey: map[string]any{schemaEnum: group.ops},
				},
			},
			"then": then,
		})
	}

	condition := object(map[string]any{
		columnKey: nonEmptyString(),
		opKey:     map[string]any{schemaEnum: operators},
		valuesKey: array(map[string]any{schemaType: schemaString}),
	}, columnKey, opKey)

	condition["allOf"] = rules

	conditions := array(condition)

	conditions["minItems"] = 1

	return object(map[string]any{
		tableKey:     nonEmptyString(),
		"conditions": conditions,
		"match": map[string]any{
			schemaEnum:    []string{"all", "any"},
			schemaDefault: "all",
		},
		"mode": map[string]any{
			schemaEnum:    []string{"pass", "reject"},
			schemaDefault: "pass",
		},
	}, tableKey, "conditions")
}

func sqlSchema() map[string]any {
	return object(map[string]any{sql: nonEmptyString()}, sql)
}

func luaSchema() map[string]any {
	column := object(map[string]any{
		name: nonEmptyString(),
		schemaType: map[string]any{schemaEnum: []table.Type{
			table.String,
			table.Integer,
			table.Number,
			table.Boolean,
			table.Date,
			table.DateTime,
			table.Duration,
		}},
	}, name, schemaType)
	output := object(map[string]any{
		name:       nonEmptyString(),
		columnsKey: array(column),
	}, name)

	schema := object(map[string]any{
		script:     nonEmptyString(),
		scriptName: nonEmptyString(),
		"outputs":  array(output),
	})

	schema["oneOf"] = []map[string]any{
		{requiredKey: []string{script}},
		{requiredKey: []string{scriptName}},
	}

	return schema
}

func array(items map[string]any) map[string]any {
	return map[string]any{schemaType: "array", "items": items}
}

func assertSchema() map[string]any {
	return object(map[string]any{
		sql: nonEmptyString(),
		"on_fail": map[string]any{
			schemaEnum:    []string{fail, "warn"},
			schemaDefault: fail,
		},
	}, sql)
}

func reportSchema() map[string]any {
	var schema map[string]any

	if err := json.Unmarshal(layout.JSONSchema(), &schema); err != nil {
		panic(err)
	}

	return schema
}

func validateZabbix(properties []byte, _ []string) []layout.FieldError {
	var props struct {
		Query string `json:"query"`
	}

	if err := json.Unmarshal(properties, &props); err != nil {
		return []layout.FieldError{
			{
				Path:    "/query",
				Code:    "invalid_query",
				Message: "Некорректный запрос Zabbix.",
			},
		}
	}

	if err := zabbix.ValidateQuery(props.Query); err != nil {
		return []layout.FieldError{
			{
				Path:    "/query",
				Code:    "invalid_query",
				Message: "Запрос Zabbix должен быть JSON-объектом с полями method и params. Разрешены только методы *.get.",
			},
		}
	}

	return nil
}
