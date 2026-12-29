package service

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"prism/internal/auth"
	"prism/internal/dsl"
)

// ExecutePublic выполняет только ту публикацию, для которой выпущена ссылка.
func (m *DashboardManager) ExecutePublic(
	ctx context.Context,
	token, password string,
	query DashboardQuery,
) (*DashboardResult, error) {
	link, err := m.openLink(ctx, token, password)
	if err != nil {
		return nil, err
	}

	return m.executeDashboard(ctx, link.ID, query, false, link)
}

func validateDashboardLink(
	doc dsl.Dashboard,
	input DashboardLinkInput,
	options map[string][]string,
) error {
	for _, id := range input.Tabs {
		if !slices.ContainsFunc(
			doc.Tabs,
			func(tab dsl.DashboardTab) bool { return tab.ID == id },
		) {
			return &auth.ValidationError{
				Field:   "tabs",
				Code:    "invalid_tab",
				Message: "Неизвестная вкладка дашборда.",
			}
		}
	}

	if _, err := selectedDashboardPanels(doc.Panels, input.Panels); err != nil {
		return err
	}

	for _, v := range doc.Variables {
		if _, fixed := input.FixedParams[v.ID]; fixed && v.Source != nil &&
			options[v.ID] == nil {
			return &auth.ValidationError{
				Field:   "fixed_params",
				Code:    "invalid_fixed_params",
				Message: "Проверьте закреплённые значения фильтров.",
			}
		}
	}

	return nil
}

type dashboardPolicy struct {
	DashboardLinkInput

	repeats map[string]string
}

// После отбора переменная может действовать только на скрытые панели группы.
func groupRepeats(doc *dsl.Dashboard, g *dsl.DashboardGroup) bool {
	for _, v := range doc.Variables {
		if v.ID == g.Repeat {
			targets := doc.VariablePanels(v)
			for _, id := range g.Panels {
				if slices.Contains(targets, id) {
					return true
				}
			}
		}
	}

	return false
}

// Панели вне вкладок общие, оба списка ограничений применяются одновременно.
func (p *dashboardPolicy) restrictLayout(
	doc *dsl.Dashboard,
) (map[string]bool, map[string]bool) {
	visible := map[string]bool{}
	tabs := map[string]bool{}

	p.repeats = map[string]string{}

	hidden := func(id string) bool {
		if len(p.Panels) > 0 && !slices.Contains(p.Panels, id) {
			return true
		}

		visible[id] = true

		return false
	}
	trim := func(items []dsl.DashboardItem) []dsl.DashboardItem {
		return slices.DeleteFunc(items, func(item dsl.DashboardItem) bool {
			g := item.Group
			if g == nil {
				return hidden(item.Panel)
			}

			g.Panels = slices.DeleteFunc(g.Panels, hidden)
			if len(g.Panels) == 0 {
				return true
			}

			if g.Repeat != "" {
				if groupRepeats(doc, g) {
					p.repeats[g.Repeat] = ""
				} else {
					g.Repeat = ""
				}
			}

			return false
		})
	}

	doc.Items = trim(doc.Items)
	doc.Tabs = slices.DeleteFunc(doc.Tabs, func(tab dsl.DashboardTab) bool {
		return len(p.Tabs) > 0 && !slices.Contains(p.Tabs, tab.ID)
	})

	for i := range doc.Tabs {
		tab := &doc.Tabs[i]

		tab.Items = trim(tab.Items)
		tabs[tab.ID] = len(tab.Items) > 0
	}

	doc.Tabs = slices.DeleteFunc(
		doc.Tabs,
		func(tab dsl.DashboardTab) bool { return !tabs[tab.ID] },
	)

	doc.Panels = slices.DeleteFunc(
		doc.Panels,
		func(panel dsl.DashboardPanel) bool { return !visible[panel.ID] },
	)
	for _, panel := range doc.Panels {
		if panel.Repeat != "" {
			p.repeats[panel.Repeat] = ""
		}
	}

	return visible, tabs
}

// restrict изменяет экземпляр публикации, прочитанный для одного запроса.
func (p *dashboardPolicy) restrict(
	doc *dsl.Dashboard,
	query *DashboardQuery,
) error {
	visible, tabs := p.restrictLayout(doc)
	editable := map[string]bool{}

	doc.Variables = slices.DeleteFunc(
		doc.Variables,
		func(v dsl.DashboardVariable) bool {
			if _, ok := p.repeats[v.ID]; ok {
				p.repeats[v.ID] = v.Type
			}

			// Закреплённый родитель может ограничивать варианты видимого фильтра.
			if _, ok := p.FixedParams[v.ID]; ok {
				return false
			}

			if len(doc.VariablePanels(v)) == 0 {
				return true
			}

			editable[v.ID] = true

			return false
		},
	)

	for i := range doc.Variables {
		v := &doc.Variables[i]

		v.Exclude = slices.DeleteFunc(
			v.Exclude,
			func(id string) bool { return !visible[id] },
		)
		maps.DeleteFunc(
			v.DependsOn,
			func(id, _ string) bool { return !editable[id] && p.FixedParams[id] == nil },
		)
	}

	for i := range doc.Panels {
		panel := &doc.Panels[i]

		panel.Actions = slices.DeleteFunc(
			panel.Actions,
			func(a dsl.DashboardAction) bool {
				switch a.Kind {
				case "tab":
					return !tabs[a.Target]
				case "details":
					return !p.AllowDrilldown
				case "url":
					return false
				case "filter":
					for id := range a.Params {
						return !editable[id]
					}
				}

				return true
			},
		)
	}

	for id := range query.Values {
		if !editable[id] {
			return invalidDashboardValue(id)
		}
	}

	if query.Repeat != nil && p.repeats[query.Repeat.ID] == "" {
		return invalidDashboardRepeat()
	}

	values := make(map[string]json.RawMessage)
	maps.Copy(values, query.Values)
	maps.Copy(values, p.FixedParams)

	query.Values = values

	return nil
}

func (p *dashboardPolicy) sanitize(result *DashboardResult) {
	result.AllowExport = p.AllowExport
	for key, panel := range result.Panels {
		// В исходной таблице могут быть поля, которые не показаны на графике.
		panel.Data = nil
		result.Panels[key] = panel
	}

	fixed := func(id string) bool { return p.FixedParams[id] != nil }

	result.Filters = slices.DeleteFunc(
		result.Filters,
		func(v DashboardFilterField) bool { return fixed(v.ID) },
	)

	for i := range result.Filters {
		field := &result.Filters[i]

		field.DependsOn = slices.DeleteFunc(field.DependsOn, fixed)
	}

	for id, raw := range p.FixedParams {
		delete(result.OptionWarnings, id)

		options := result.Options[id]
		if kind := p.repeats[id]; kind != "" && options != nil {
			match := dashboardPredicate(kind, raw, options)

			result.Options[id] = slices.DeleteFunc(
				options,
				func(value string) bool { return match == nil || !match(value) },
			)
		} else {
			delete(result.Options, id)
		}
	}
}
