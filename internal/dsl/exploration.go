package dsl

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strconv"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Exploration хранит конфигурацию исследования без сессии и результатов.
type Exploration struct {
	SchemaVersion int              `json:"schema_version"`
	Name          *string          `json:"name,omitzero"`
	Description   *string          `json:"description,omitzero"`
	Notes         *string          `json:"notes,omitzero"`
	Display       jsontext.Value   `json:"display,omitzero"`
	ActiveTab     string           `json:"active_tab,omitzero"`
	Tabs          []ExplorationTab `json:"tabs"`
}

// ExplorationTab задаёт независимую область имён и порядок обработки.
type ExplorationTab struct {
	ID         string                 `json:"id"`
	Title      *string                `json:"title,omitzero"`
	State      jsontext.Value         `json:"state,omitzero"`
	ActiveView string                 `json:"active_view,omitzero"`
	Sources    []ExplorationSource    `json:"sources,omitzero"`
	Parameters []ExplorationParameter `json:"parameters,omitzero"`
	Steps      []ExplorationStep      `json:"steps,omitzero"`
	Views      []ExplorationView      `json:"views,omitzero"`
}

// ExplorationSource хранит настройки конкретного вида источника.
type ExplorationSource struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Settings jsontext.Value `json:"settings,omitzero"`
}

// ExplorationParameter сохраняет значение без преобразования чисел в float64.
type ExplorationParameter struct {
	ID    string         `json:"id"`
	Value jsontext.Value `json:"value,omitzero"`
}

// ExplorationStep получает данные из источников и результатов предыдущих шагов.
type ExplorationStep struct {
	ID         string         `json:"id"`
	Mode       string         `json:"mode"`
	Execution  string         `json:"execution"`
	Sources    []string       `json:"sources,omitzero"`
	Parameters []string       `json:"parameters,omitzero"`
	Inputs     []string       `json:"inputs,omitzero"`
	Query      jsontext.Value `json:"query,omitzero"`
}

// ExplorationView описывает одно из представлений результата шага.
type ExplorationView struct {
	ID       string         `json:"id"`
	Step     string         `json:"step"`
	Kind     string         `json:"kind"`
	Settings jsontext.Value `json:"settings,omitzero"`
}

const (
	parametersKey = "parameters"
	sourcesKey    = "sources"
	kindKey       = "kind"
	valueKey      = "value"
	stateKey      = "state"
	minItemsKey   = "minItems"
)

var explorationSchema = sync.OnceValue(func() *jsonschema.Schema {
	id := schema{typeKey: stringType, patternKey: NodeIDPattern}
	text := schema{typeKey: stringType}
	settings := schema{typeKey: objectType}
	list := func(item schema) schema { return schema{typeKey: arrayType, itemsKey: item} }
	source := objectSchema(schema{
		idKey:      id,
		kindKey:    schema{typeKey: stringType, minLengthKey: 1},
		"settings": settings,
	}, idKey, kindKey)
	parameter := objectSchema(schema{idKey: id, valueKey: schema{}}, idKey)
	step := objectSchema(schema{
		idKey: id,
		"mode": schema{
			enumKey: []string{"builder", "sql", "pipeline", "transform"},
		},
		"execution":   schema{enumKey: []string{"source", "duckdb"}},
		sourcesKey:    list(id),
		parametersKey: list(id),
		inputsKey:     list(id),
		"query":       schema{},
	}, idKey, "mode", "execution")
	view := objectSchema(schema{
		idKey:  id,
		"step": id,
		kindKey: schema{
			enumKey: []string{"table", "chart", "statistics", "json"},
		},
		"settings": settings,
	}, idKey, "step", kindKey)
	tab := objectSchema(schema{
		idKey:         id,
		titleKey:      text,
		"active_view": id,
		stateKey:      settings,
		sourcesKey:    list(source),
		parametersKey: list(parameter),
		"steps":       list(step),
		"views":       list(view),
	}, idKey)
	_, compiled := compileSchema(objectSchema(schema{
		schemaVersionKey: schema{typeKey: integerType, constKey: Version},
		nameKey:          text,
		"description":    text,
		"notes":          text,
		"display":        settings,
		"active_tab":     id,
		"tabs": schema{
			typeKey:     arrayType,
			itemsKey:    tab,
			minItemsKey: 1,
		},
	}, schemaVersionKey, "tabs"))

	return compiled
})

// ValidateExploration проверяет структуру и локальные ссылки без обращения к источникам.
func ValidateExploration(raw []byte) (Exploration, ValidationResult) {
	var doc Exploration

	if err := json.Unmarshal(
		raw,
		&doc,
		json.RejectUnknownMembers(true),
	); err != nil {
		return Exploration{}, NewValidationResult(
			[]FieldError{decodeError(err)},
		)
	}

	if issue := checkEnvelope(doc.SchemaVersion, nil); issue != nil {
		return Exploration{}, NewValidationResult([]FieldError{*issue})
	}

	if issues := validateSchema(raw, explorationSchema()); len(issues) > 0 {
		return Exploration{}, NewValidationResult(issues)
	}

	if issues := doc.referenceIssues(); len(issues) > 0 {
		return Exploration{}, NewValidationResult(issues)
	}

	return doc, NewValidationResult(nil)
}

func (doc Exploration) referenceIssues() []FieldError {
	var issues []FieldError

	register := func(ids map[string]bool, id string, path jsontext.Pointer) {
		if ids[id] {
			issues = addIssue(
				issues,
				path.AppendToken(idKey),
				"duplicate_id",
				"Идентификатор уже используется.",
			)
		}

		ids[id] = true
	}
	check := func(ids map[string]bool, id string, path jsontext.Pointer) {
		if id != "" && !ids[id] {
			issues = addIssue(
				issues,
				path,
				"unknown_reference",
				"Объект по ссылке недоступен в этой области.",
			)
		}
	}
	checkList := func(ids map[string]bool, refs []string, path jsontext.Pointer) {
		for i, id := range refs {
			check(ids, id, path.AppendToken(strconv.Itoa(i)))
		}
	}
	tabs := map[string]bool{}

	for i, tab := range doc.Tabs {
		path := jsontext.Pointer("/tabs").AppendToken(strconv.Itoa(i))
		register(tabs, tab.ID, path)

		sources := map[string]bool{}
		for j, source := range tab.Sources {
			register(
				sources,
				source.ID,
				path.AppendToken(sourcesKey).AppendToken(strconv.Itoa(j)),
			)
		}

		parameters := map[string]bool{}
		for j, param := range tab.Parameters {
			register(
				parameters,
				param.ID,
				path.AppendToken(parametersKey).AppendToken(strconv.Itoa(j)),
			)
		}

		steps := map[string]bool{}
		for j, step := range tab.Steps {
			p := path.AppendToken("steps").AppendToken(strconv.Itoa(j))
			checkList(sources, step.Sources, p.AppendToken(sourcesKey))
			checkList(parameters, step.Parameters, p.AppendToken(parametersKey))
			checkList(steps, step.Inputs, p.AppendToken(inputsKey))
			register(steps, step.ID, p)
		}

		views := map[string]bool{}
		for j, view := range tab.Views {
			p := path.AppendToken("views").AppendToken(strconv.Itoa(j))
			check(steps, view.Step, p.AppendToken("step"))
			register(views, view.ID, p)
		}

		check(views, tab.ActiveView, path.AppendToken("active_view"))
	}

	check(tabs, doc.ActiveTab, "/active_tab")

	return issues
}
