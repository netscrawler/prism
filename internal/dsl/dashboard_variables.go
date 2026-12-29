package dsl

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
)

const (
	scopeKey       = "scope"
	dashboardScope = "dashboard"
	groupKey       = "group"
	panelKey       = "panel"
)

// DashboardVariable задаёт область фильтра и источник вариантов выбора.
type DashboardVariable struct {
	ID           string            `json:"id"`
	Type         string            `json:"type"`
	Scope        string            `json:"scope"`
	Target       string            `json:"target,omitempty"`
	Column       string            `json:"column"`
	Exclude      []string          `json:"exclude,omitempty"`
	Options      []string          `json:"options,omitempty"`
	Source       *DashboardSource  `json:"source,omitempty"`
	OptionColumn string            `json:"option_column,omitempty"`
	DependsOn    map[string]string `json:"depends_on,omitempty"`
}

func dashboardVariableSchema(id schema) schema {
	column := schema{typeKey: stringType, minLengthKey: 1}
	source := objectSchema(
		schema{
			scopeKey: schema{constKey: "shared"},
			nodeKey:  id,
			tableKey: column,
		},
		scopeKey,
		nodeKey,
		tableKey,
	)
	options := referencesSchema(column)

	options["minItems"] = 1

	return objectSchema(schema{
		idKey: id,
		typeKey: schema{
			enumKey: []string{
				"single",
				"multi",
				"text",
				"number",
				"range",
				"date",
				"period",
				"toggle",
			},
		},
		scopeKey: schema{
			enumKey: []string{dashboardScope, "tab", groupKey, panelKey},
		},
		"target":        id,
		"column":        column,
		"exclude":       referencesSchema(id),
		"options":       options,
		"source":        source,
		"option_column": column,
		"depends_on": schema{
			typeKey:         objectType,
			"propertyNames": id,
			additionalKey:   column,
		},
	}, idKey, typeKey, scopeKey, "column")
}

// VariablePanels возвращает панели в области действия переменной без исключённых.
func (d Dashboard) VariablePanels(v DashboardVariable) []string {
	panels := d.variableScope(v)

	return slices.DeleteFunc(
		panels,
		func(id string) bool { return slices.Contains(v.Exclude, id) },
	)
}

// nil означает неизвестную область, пустой список допустим для пустой вкладки или группы.
func (d Dashboard) variableScope(v DashboardVariable) []string {
	ids := []string{}
	switch v.Scope {
	case dashboardScope, panelKey:
		for _, p := range d.Panels {
			if v.Scope == dashboardScope || p.ID == v.Target {
				ids = append(ids, p.ID)
			}
		}

		if v.Scope == dashboardScope || len(ids) > 0 {
			return ids
		}

	case "tab":
		for _, tab := range d.Tabs {
			if tab.ID != v.Target {
				continue
			}

			for _, item := range tab.Items {
				if item.Group != nil {
					ids = append(ids, item.Group.Panels...)
				} else {
					ids = append(ids, item.Panel)
				}
			}

			return ids
		}

	case groupKey:
		group := func(items []DashboardItem) []string {
			for _, item := range items {
				if item.Group != nil && item.Group.ID == v.Target {
					return append(ids, item.Group.Panels...)
				}
			}

			return nil
		}
		for _, tab := range d.Tabs {
			if panels := group(tab.Items); panels != nil {
				return panels
			}
		}

		return group(d.Items)
	}

	return nil
}

func (v DashboardVariable) hasChoices() bool {
	return v.Type == "single" || v.Type == "multi"
}

func (d Dashboard) variableIssues(shared *graph) []FieldError {
	_, issues := d.VariableOrder()
	for i, v := range d.Variables {
		base := variablePath(i)
		panels := d.variableScope(v)

		if panels == nil || v.Scope == dashboardScope && v.Target != "" {
			issues = addIssue(
				issues,
				base.AppendToken("target"),
				"invalid_scope",
				"Проверьте область действия фильтра.",
			)
		}

		for j, id := range v.Exclude {
			if !slices.Contains(panels, id) {
				issues = addIssue(
					issues,
					base.AppendToken("exclude").AppendToken(strconv.Itoa(j)),
					"unknown_panel",
					"Панель не входит в область действия фильтра.",
				)
			}
		}

		if v.hasChoices() != (v.Source != nil || v.Options != nil) ||
			v.Source != nil && v.Options != nil {
			issues = addIssue(
				issues,
				base.AppendToken("options"),
				"invalid_options",
				"Укажите один источник вариантов только для выбора из списка.",
			)
		}

		if (v.Source != nil) != (v.OptionColumn != "") {
			issues = addIssue(
				issues,
				base.AppendToken("option_column"),
				"invalid_options",
				"Для источника нужна колонка вариантов.",
			)
		}

		if v.Source != nil {
			for _, issue := range shared.checkDashboardSource(nil, *v.Source) {
				issue.Path = string(base) + issue.Path
				issues = append(issues, issue)
			}
		} else if len(v.DependsOn) > 0 {
			issues = addIssue(
				issues,
				base.AppendToken("depends_on"),
				"invalid_options",
				"Зависимому списку нужна таблица вариантов.",
			)
		}
	}

	return issues
}

func variablePath(i int) jsontext.Pointer {
	return jsontext.Pointer("/variables").AppendToken(strconv.Itoa(i))
}

// VariableOrder возвращает индексы переменных от родителей к зависимым спискам.
func (d Dashboard) VariableOrder() ([]int, []FieldError) {
	var issues []FieldError

	indexes := map[string]int{}

	for i, v := range d.Variables {
		if _, ok := indexes[v.ID]; ok {
			issues = addIssue(
				issues,
				variablePath(i).AppendToken(idKey),
				"duplicate_id",
				"Идентификатор уже используется.",
			)
		}

		indexes[v.ID] = i
	}

	order := make([]int, 0, len(d.Variables))
	visiting := make([]bool, len(d.Variables))
	done := make([]bool, len(d.Variables))

	var visit func(int)

	visit = func(i int) {
		if done[i] {
			return
		}

		visiting[i] = true
		for _, id := range slices.Sorted(maps.Keys(d.Variables[i].DependsOn)) {
			parent, ok := indexes[id]
			field := variablePath(i).AppendToken("depends_on").AppendToken(id)

			switch {
			case !ok:
				issues = addIssue(
					issues,
					field,
					"unknown_variable",
					"Переменная не найдена.",
				)

			case visiting[parent]:
				issues = addIssue(
					issues,
					field,
					"cycle",
					"Циклическая зависимость переменных.",
				)

			default:
				visit(parent)
			}
		}

		visiting[i] = false
		done[i] = true
		order = append(order, i)
	}

	for i := range d.Variables {
		visit(i)
	}

	return order, issues
}

func (d Dashboard) checkRepeat(
	issues []FieldError,
	path jsontext.Pointer,
	id string,
	panels []string,
) []FieldError {
	for _, v := range d.Variables {
		if v.ID != id || !v.hasChoices() {
			continue
		}

		for _, target := range d.VariablePanels(v) {
			if slices.Contains(panels, target) {
				return issues
			}
		}
	}

	return addIssue(
		issues,
		path.AppendToken(repeatKey),
		"invalid_repeat",
		"Выберите переменную со списком вариантов, действующую хотя бы на одну панель.",
	)
}
