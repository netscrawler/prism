package dataset

import (
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"prism/internal/dsl"
	"prism/internal/params"
)

// Publications содержит только опубликованные версии одного набора.
type Publications struct {
	Latest   int
	Versions map[int]dsl.Dataset
}

// Consumer выбирает таблицу и задаёт привязки по именам параметров набора.
// При Version == nil используется последняя публикация.
type Consumer struct {
	Version    *int                       `json:"version,omitempty"`
	Table      string                     `json:"table"`
	References map[string]string          `json:"references,omitempty"`
	Constants  map[string]json.RawMessage `json:"constants,omitempty"`
}

// Selection указывает на выход конкретной публикации.
type Selection struct {
	Version int
	Output  dsl.DatasetOutput
}

// Select проверяет доступность выхода и привязки без выполнения графа.
func (p Publications) Select(
	c Consumer,
	report []params.Decl,
) (Selection, error) {
	version := p.Latest
	if c.Version != nil {
		version = *c.Version
	}

	definition, ok := p.Versions[version]
	if !ok {
		return Selection{}, fmt.Errorf(
			"версия набора %d не опубликована",
			version,
		)
	}

	for _, output := range definition.Outputs {
		if c.Table == "" || output.Table != c.Table {
			continue
		}

		if err := c.validateBindings(
			definition.Parameters,
			report,
		); err != nil {
			return Selection{}, err
		}

		return Selection{Version: version, Output: output}, nil
	}

	return Selection{}, fmt.Errorf(
		"таблица %q отсутствует среди выходов набора",
		c.Table,
	)
}

func (c Consumer) validateBindings(decls, report []params.Decl) error {
	static := make([]params.Decl, 0, len(decls))
	targets := make(map[string]params.Type, len(c.References))

	for _, decl := range decls {
		if _, ok := c.References[decl.Name]; ok {
			targets[decl.Name] = decl.Type
		} else {
			static = append(static, decl)
		}
	}

	sources := make(map[string]params.Type, len(report))
	for _, decl := range report {
		sources[decl.Name] = decl.Type
	}

	for name, ref := range c.References {
		target, ok := targets[name]
		if !ok {
			return fmt.Errorf("неизвестный параметр набора %q", name)
		}

		if _, supplied := c.Constants[name]; supplied {
			return fmt.Errorf(
				"для параметра %q заданы и ссылка, и константа",
				name,
			)
		}

		source, ok := sources[ref]
		if !ok {
			return fmt.Errorf(
				"для %q указан неизвестный параметр отчёта %q",
				name,
				ref,
			)
		}

		if source != target {
			return fmt.Errorf("типы параметров %q и %q различаются", name, ref)
		}
	}

	if _, issues := params.Validate(static, c.Constants); len(issues) > 0 {
		return issues[0]
	}

	return nil
}

// Bind переносит фактические значения отчёта в запрос выбранной публикации.
func (s Source) Bind(
	decls []params.Decl,
	values params.Values,
) (map[string]json.RawMessage, error) {
	raw := make(map[string]json.RawMessage, len(s.Constants)+len(s.References))
	maps.Copy(raw, s.Constants)

	for name, ref := range s.References {
		value, ok := values[ref]
		if !ok {
			continue
		}

		if date, ok := value.(time.Time); ok {
			for _, decl := range decls {
				if decl.Name == ref && decl.Type == params.TypeDate {
					value = date.Format(time.DateOnly)

					break
				}
			}
		}

		data, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}

		raw[name] = data
	}

	return raw, nil
}
