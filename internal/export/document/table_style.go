package document

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"prism/internal/export/expr"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

const (
	targetRow  = "row"
	targetCell = "cell"
)

type formattingRule struct {
	index int
	when  string
	style Decoration
	scale *tableColorScale
}

type tableStyles struct {
	engine *expr.RowEngine
	rules  []formattingRule
	cells  [][]formattingRule
	bars   []miniBarStyle
}

func applyTableStyles(
	ctx context.Context,
	view *TableView,
	source []table.Column,
	rows [][]any,
	index map[string]int,
	conditions []layout.Condition,
) error {
	bars, barErr := prepareMiniBars(ctx, view, source, rows, index)
	if barErr != nil {
		return barErr
	}

	if len(conditions) == 0 && len(bars) == 0 {
		return nil
	}

	styles := tableStyles{
		bars:  bars,
		cells: make([][]formattingRule, len(view.Columns)),
	}
	for i, condition := range conditions {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := styles.addRule(
			ctx, i,
			condition,
			view.Columns,
			source,
			rows,
			index,
		); err != nil {
			return err
		}
	}

	var input []map[string]any

	if styles.engine != nil {
		var err error

		input, err = tableCELRows(ctx, source, rows)
		if err != nil {
			return err
		}
	}

	for i, cells := range view.AllCells {
		if err := ctx.Err(); err != nil {
			return err
		}

		var row map[string]any

		if input != nil {
			row = input[i]
		}

		if err := styles.applyRow(ctx, row, input, cells); err != nil {
			return err
		}
	}

	return nil
}

func (s *tableStyles) addRule(
	ctx context.Context,
	position int,
	condition layout.Condition,
	columns []layout.Column,
	source []table.Column,
	rows [][]any,
	index map[string]int,
) error {
	if condition.Scale != nil {
		scale, err := prepareColorScale(
			ctx, position,
			*condition.Scale,
			source,
			rows,
			index,
		)
		if err != nil {
			return err
		}

		s.addCellRule(
			columns,
			[]string{condition.Scale.Field},
			formattingRule{scale: scale},
		)

		return nil
	}

	rule, err := s.prepareRule(condition)
	if err != nil {
		return err
	}

	rule.index = position

	switch condition.Target {
	case targetRow:
		s.rules = append(s.rules, rule)
	case targetCell:
		if len(condition.Columns) == 0 {
			return blockFailure("Условие для ячейки требует указать колонки.")
		}

		for _, field := range condition.Columns {
			if _, found := index[field]; !found {
				return blockFailure(
					"Колонка условного оформления отсутствует во входной таблице.",
				)
			}
		}

		s.addCellRule(columns, condition.Columns, rule)

	default:
		return blockFailure("Неизвестная область условного оформления.")
	}

	return nil
}

func (s *tableStyles) addCellRule(
	columns []layout.Column,
	fields []string,
	rule formattingRule,
) {
	for i, column := range columns {
		if slices.Contains(fields, column.Field) {
			s.cells[i] = append(s.cells[i], rule)
		}
	}
}

func (s *tableStyles) prepareRule(
	condition layout.Condition,
) (formattingRule, error) {
	if s.engine == nil {
		engine, err := expr.NewRowEngine()
		if err != nil {
			return formattingRule{}, blockFailure(
				"Не удалось подготовить условия оформления.",
			)
		}

		s.engine = engine
	}

	if err := s.engine.Compile(condition.When); err != nil {
		return formattingRule{}, blockFailure(
			"Не удалось скомпилировать условие оформления.",
		)
	}

	style, err := ruleDecoration(condition)
	if err != nil {
		return formattingRule{}, err
	}

	return formattingRule{when: condition.When, style: style}, nil
}

func ruleDecoration(condition layout.Condition) (Decoration, error) {
	preset, found := layout.StylePresets[condition.Style]
	if condition.Style != "" && !found {
		return Decoration{}, blockFailure(
			"Неизвестный стиль условного оформления.",
		)
	}

	background, err := resolvePaletteColor(cmp.Or(condition.BG, preset.BG))
	if err != nil {
		return Decoration{}, err
	}

	foreground, err := resolvePaletteColor(cmp.Or(condition.FG, preset.FG))
	if err != nil {
		return Decoration{}, err
	}

	return Decoration{
		BG:     background,
		FG:     foreground,
		Bold:   condition.Bold != nil && *condition.Bold,
		Italic: condition.Italic != nil && *condition.Italic,
	}, nil
}

func tableCELRows(
	ctx context.Context,
	columns []table.Column,
	rows [][]any,
) ([]map[string]any, error) {
	result := make([]map[string]any, len(rows))
	for i, values := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		row := make(map[string]any, len(columns))
		for j, column := range columns {
			row[column.Name] = values[j]
		}

		result[i] = row
	}

	return result, nil
}

func (s *tableStyles) applyRow(
	ctx context.Context,
	row map[string]any,
	rows []map[string]any,
	cells []Cell,
) error {
	var rowStyle Decoration

	for _, rule := range s.rules {
		matched, err := s.match(ctx, rule, row, nil, rows)
		if err != nil {
			return err
		}

		if matched {
			rowStyle = rule.style
		}
	}

	for i := range cells {
		cell := &cells[i]

		cell.Style = rowStyle

		if err := s.applyCell(ctx, row, rows, cell, s.cells[i]); err != nil {
			return err
		}

		if len(s.bars) != 0 {
			cell.Bar = s.bars[i].ratio(cell.Raw)
		}
	}

	return nil
}

func (s *tableStyles) applyCell(
	ctx context.Context,
	row map[string]any,
	rows []map[string]any,
	cell *Cell,
	rules []formattingRule,
) error {
	for _, rule := range rules {
		if rule.scale != nil {
			if cell.Raw != nil {
				cell.Style.BG = rule.scale.color(numericTableValue(cell.Raw))
			}

			continue
		}

		matched, err := s.match(ctx, rule, row, cell.Raw, rows)
		if err != nil {
			return err
		}

		if matched {
			cell.Style = rule.style
		}
	}

	return nil
}

func (s *tableStyles) match(
	ctx context.Context,
	rule formattingRule,
	row map[string]any,
	value any,
	rows []map[string]any,
) (bool, error) {
	matched, err := s.engine.Match(ctx, rule.when, row, value, rows)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return false, ctxErr
		}

		return false, withBlockPath(
			blockFailure("Не удалось вычислить условие оформления."),
			fmt.Sprintf("/conditional/%d/when", rule.index),
		)
	}

	return matched, nil
}
