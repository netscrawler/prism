package dsl

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
	"support_bot/internal/params"
)

// DashboardClickReference содержит действие блока, его входную таблицу и путь в DSL.
type DashboardClickReference struct {
	Action layout.OnClick
	Table  string
	Path   jsontext.Pointer
}

// DashboardClicks перечисляет действия блоков выходного узла отчёта.
func (n Node) DashboardClicks(index int) ([]DashboardClickReference, error) {
	if n.Component != reportOutput {
		return nil, nil
	}

	var properties layout.Report

	if err := json.Unmarshal(n.Properties, &properties); err != nil {
		return nil, err
	}

	var result []DashboardClickReference

	collect := func(rows []layout.Row, base jsontext.Pointer) {
		for rowIndex, row := range rows {
			path := base.AppendToken(strconv.Itoa(rowIndex)).
				AppendToken("blocks")
			for blockIndex, block := range row.Blocks {
				if block.OnClick != nil {
					result = append(result, DashboardClickReference{
						Action: *block.OnClick,
						Table:  block.Table,
						Path: path.AppendToken(strconv.Itoa(blockIndex)).
							AppendToken("on_click"),
					})
				}
			}
		}
	}

	base := nodePath(index).AppendToken(propertiesKey).AppendToken("layout")
	collect(properties.Layout.Rows, base.AppendToken("rows"))

	for tabIndex, tab := range properties.Layout.Tabs {
		path := base.AppendToken("tabs").
			AppendToken(strconv.Itoa(tabIndex)).
			AppendToken("rows")
		collect(tab.Rows, path)
	}

	return result, nil
}

func (g *graph) checkDashboardFilters(parameters []params.Decl) {
	declared := make(map[string]params.Type, len(parameters))
	for _, decl := range parameters {
		declared[decl.Name] = decl.Type
	}

	for index, node := range g.nodes {
		clicks, err := node.DashboardClicks(index)
		if err != nil {
			g.issues = addIssue(
				g.issues,
				nodePath(index).AppendToken(propertiesKey),
				"invalid_schema",
				"Некорректное описание выхода отчёта.",
			)

			continue
		}

		for _, click := range clicks {
			if click.Action.Action == "filter" {
				g.checkDashboardFilter(index, click, declared)
			}
		}
	}
}

func (g *graph) checkDashboardFilter(
	index int,
	click DashboardClickReference,
	declared map[string]params.Type,
) {
	kind, exists := declared[click.Action.Param]
	if !exists {
		g.issues = addIssue(g.issues, click.Path.AppendToken("param"),
			"param_unknown", "Параметр фильтра не объявлен в отчёте.")

		return
	}

	columns := g.inputColumns(index, click.Table)
	if len(columns) == 0 {
		return
	}

	column := slices.IndexFunc(columns, func(column table.Column) bool {
		return column.Name == click.Action.Field
	})
	path := click.Path.AppendToken("field")

	switch {
	case column < 0:
		g.issues = addIssue(
			g.issues,
			path,
			"click_field_not_found",
			"Колонка действия не объявлена во входной таблице.",
		)

	case params.Type(columns[column].Type) != kind &&
		(columns[column].Type != table.Integer || kind != params.TypeNumber):
		g.issues = addIssue(
			g.issues,
			path,
			"param_type",
			"Тип колонки не соответствует типу параметра фильтра.",
		)
	}
}

func (g *graph) inputColumns(index int, name string) []table.Column {
	for _, input := range g.inputs[index] {
		for _, output := range g.outputs[input] {
			if output.name == name {
				return output.columns
			}
		}
	}

	return nil
}
