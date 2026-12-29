package dsl

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strconv"

	"prism/internal/export/layout"

	"github.com/google/uuid"
)

const (
	urlAction    = "url"
	filterAction = "filter"
	tabAction    = "tab"
)

// DashboardAction связывает выбор точки или ячейки с действием в кабинете.
type DashboardAction struct {
	Kind   string            `json:"kind"`
	Series string            `json:"series,omitempty"`
	Column string            `json:"column,omitempty"`
	Target string            `json:"target,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	URL    string            `json:"url,omitempty"`
}

func dashboardActionSchema(id schema) schema {
	text := schema{typeKey: stringType, minLengthKey: 1}

	return objectSchema(schema{
		"kind": schema{
			enumKey: []string{
				filterAction,
				"details",
				tabAction,
				dashboardScope,
				"report",
				urlAction,
				"explore",
			},
		},
		"series": text,
		"column": text,
		"target": text,
		"url":    text,
		"params": schema{
			typeKey:         objectType,
			"propertyNames": id,
			additionalKey:   text,
		},
	}, "kind")
}

func (p DashboardPanel) checkActions(
	d Dashboard,
	issues []FieldError,
) []FieldError {
	seen := make(map[string]bool, len(p.Actions))
	for i, a := range p.Actions {
		scope := cmp.Or(a.Column, a.Series)
		path := jsontext.Pointer("/actions").AppendToken(strconv.Itoa(i))

		switch {
		case !p.supportsAction(a):
			issues = addIssue(
				issues,
				path,
				"invalid_schema",
				"Проверьте тип панели, серию или столбец действия.",
			)

		case seen[scope]:
			issues = addIssue(
				issues,
				path,
				"invalid_schema",
				"Для этого элемента уже задано действие.",
			)

		case !a.validTarget(d):
			issues = addIssue(
				issues,
				path,
				"invalid_schema",
				"Проверьте цель и параметры действия.",
			)
		}

		seen[scope] = true
	}

	return issues
}

func (p DashboardPanel) supportsAction(a DashboardAction) bool {
	if p.Source == nil {
		return false
	}

	v := p.Visualization
	if v == nil || v.Kind == tableKey || v.Kind == conditionalTable ||
		v.Kind == "pivot" {
		return a.Column != "" && a.Series == ""
	}

	if a.Column != "" {
		return false
	}

	for _, field := range a.Params {
		if field != "x" && field != "y" {
			return false
		}
	}

	switch layout.ChartKind(v.Kind) {
	case layout.ChartKindLine, layout.ChartKindPie, layout.ChartKindDoughnut:
		return a.Series == "" || v.Y == a.Series
	case layout.ChartKindBar, layout.ChartKindArea, layout.ChartKindCombo:
		return a.Series == "" ||
			slices.ContainsFunc(
				v.Series,
				func(s layout.Series) bool { return s.Field == a.Series },
			)

	default:
		return false
	}
}

func (a DashboardAction) validTarget(d Dashboard) bool {
	if a.Kind == urlAction {
		return a.Target == "" && a.Params == nil && validDashboardLink(a.URL)
	}

	if a.URL != "" {
		return false
	}

	switch a.Kind {
	case filterAction:
		return a.Target == "" && len(a.Params) == 1 &&
			slices.ContainsFunc(
				d.Variables,
				func(v DashboardVariable) bool { return a.Params[v.ID] != "" },
			)

	case tabAction:
		return a.Params == nil &&
			slices.ContainsFunc(
				d.Tabs,
				func(tab DashboardTab) bool { return tab.ID == a.Target },
			)

	case dashboardScope, "report":
		return len(a.Target) == 36 && uuid.Validate(a.Target) == nil &&
			len(a.Params) > 0

	default:
		return a.Target == "" && a.Params == nil
	}
}
