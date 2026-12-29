package service

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"prism/internal/dsl"
)

// Для расчёта одной панели важен и повтор её родительской группы.
func dashboardRepeats(doc dsl.Dashboard) map[string]string {
	repeats := make(map[string]string)
	for _, panel := range doc.Panels {
		repeats[panel.ID] = panel.Repeat
	}

	groups := func(items []dsl.DashboardItem) {
		for _, item := range items {
			if g := item.Group; g != nil && g.Repeat != "" {
				for _, id := range g.Panels {
					repeats[id] = g.Repeat
				}
			}
		}
	}
	groups(doc.Items)

	for _, tab := range doc.Tabs {
		groups(tab.Items)
	}

	return repeats
}

func (r *DashboardRepeat) matches(id string) bool {
	if id == "" {
		return r == nil
	}

	return r != nil && r.ID == id && r.Value != nil
}

func selectSnapshot(doc dsl.Dashboard, q *DashboardQuery) error {
	in := q.export
	visible := make(map[string]bool)

	for _, p := range doc.Panels {
		hidden := p.Responsive[in.Device].Hidden

		visible[p.ID] = hidden == nil || !*hidden
	}

	q.Panels = nil
	if len(in.Panels) > 0 {
		p := in.Panels[0]
		if !visible[p.ID] {
			return invalidExport()
		}

		if !p.Repeat.matches(dashboardRepeats(doc)[p.ID]) {
			return invalidDashboardRepeat()
		}

		q.Panels = []string{p.ID}

		return nil
	}

	for _, id := range in.Tabs {
		start := len(q.Panels)
		ids := doc.VariablePanels(
			dsl.DashboardVariable{Scope: "tab", Target: id},
		)

		for _, panel := range ids {
			if visible[panel] {
				q.Panels = append(q.Panels, panel)
			}
		}

		if len(q.Panels) == start {
			return invalidExport()
		}
	}

	if len(in.Tabs) == 0 {
		for _, p := range doc.Panels {
			if visible[p.ID] {
				q.Panels = append(q.Panels, p.ID)
			}
		}
	}

	if len(q.Panels) == 0 {
		return invalidExport()
	}

	return nil
}

func (q DashboardQuery) snapshotCopies(
	doc dsl.Dashboard,
	options map[string][]string,
) map[string][]*DashboardRepeat {
	const limit = 10

	copies := map[string][]*DashboardRepeat{"": {nil}}

	for _, v := range doc.Variables {
		list := options[v.ID]

		var match dashboardMatch

		if raw, ok := q.Values[v.ID]; ok {
			match = dashboardPredicate(v.Type, raw, list)
		}

		seen := make(map[string]bool)
		for _, value := range list {
			if seen[value] || match != nil && !match(value) {
				continue
			}

			seen[value] = true
			copies[v.ID] = append(
				copies[v.ID],
				&DashboardRepeat{ID: v.ID, Value: &value},
			)

			if len(copies[v.ID]) == limit {
				break
			}
		}
	}

	return copies
}

func snapshotLabel(title string, r *DashboardRepeat) string {
	if r == nil {
		return title
	}

	return title + " · " + cmp.Or(*r.Value, "(пусто)")
}

func (q DashboardQuery) snapshotResult(
	ctx context.Context,
	loc *time.Location,
	doc dsl.Dashboard,
	results map[string]DashboardPanelResult,
) (*DashboardResult, error) {
	selected := dashboardOptionResults(doc, results)

	options, err := dashboardSelection(ctx, loc, doc, q, selected)
	if err != nil {
		return nil, err
	}

	copies := q.snapshotCopies(doc, options.Options)
	repeats := dashboardRepeats(doc)
	out := &DashboardResult{Panels: make(map[string]DashboardPanelResult)}
	keys := make(map[string][]string)

	var layout []dsl.DashboardPanel

	for _, panel := range doc.Panels {
		id := panel.ID
		if !slices.Contains(q.Panels, id) {
			continue
		}

		variable := repeats[id]
		if variable != "" && options.Options[variable] == nil {
			return nil, invalidExport()
		}

		for i, r := range copies[variable] {
			if len(q.export.Panels) > 0 && r != nil &&
				*q.export.Panels[0].Repeat.Value != *r.Value {
				continue
			}

			selected[id] = results[id]
			q.Repeat = r

			view, err := dashboardSelection(ctx, loc, doc, q, selected)
			if err != nil {
				return nil, err
			}

			delete(selected, id)

			p := view.Panels[id]
			if p.Error != "" || panel.Source != nil && p.Visualization == nil {
				return nil, invalidExport()
			}

			key := id
			if r != nil {
				key += "@" + strconv.Itoa(i)
			}

			keys[id] = append(keys[id], key)
			out.Panels[key] = DashboardPanelResult{
				Static:        p.Static,
				Visualization: p.Visualization,
				Warning:       p.Warning,
			}

			layout = append(layout, dsl.DashboardPanel{
				ID:         key,
				Title:      snapshotLabel(cmp.Or(panel.Title, id), r),
				Layout:     panel.Layout,
				Responsive: panel.Responsive,
			})
		}
	}

	if len(layout) == 0 {
		return nil, invalidExport()
	}

	out.setLayout(layout, false)

	if len(q.export.Panels) > 0 {
		// В одиночном PNG не оставляем место для остальных панелей сетки.
		out.Layout, out.Responsive = nil, nil
		out.Items = []dsl.DashboardItem{{Panel: layout[0].ID}}

		return out, nil
	}

	out.Items = snapshotItems(doc.Items, keys, copies)
	for _, tab := range doc.Tabs {
		tab.Items = snapshotItems(tab.Items, keys, copies)
		if len(tab.Items) > 0 {
			out.Tabs = append(out.Tabs, tab)
		}
	}

	if len(q.export.Tabs) > 0 && len(out.Tabs) != len(q.export.Tabs) {
		return nil, invalidExport()
	}

	return out, nil
}

func snapshotItems(
	items []dsl.DashboardItem,
	keys map[string][]string,
	copies map[string][]*DashboardRepeat,
) []dsl.DashboardItem {
	var out []dsl.DashboardItem

	for _, item := range items {
		g := item.Group
		if g == nil {
			for _, key := range keys[item.Panel] {
				out = append(out, dsl.DashboardItem{Panel: key})
			}

			continue
		}

		for i, r := range copies[g.Repeat] {
			group := &dsl.DashboardGroup{ID: snapshotLabel(g.ID, r)}
			for _, id := range g.Panels {
				if r == nil {
					group.Panels = append(group.Panels, keys[id]...)
				} else if len(keys[id]) > 0 {
					group.Panels = append(group.Panels, keys[id][i])
				}
			}

			if len(group.Panels) > 0 {
				out = append(out, dsl.DashboardItem{Group: group})
			}
		}
	}

	return out
}
