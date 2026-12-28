package document

import (
	"context"
	"fmt"
	"slices"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

const (
	defaultTableLimit = 1000
	maxTableLimit     = 10000
)

type tableColumn struct {
	source int
	view   layout.Column
	spec   format.Spec
	numFmt string
}

type tableSort struct {
	source int
	desc   bool
}

type tableGroup struct {
	title      string
	start, end int
}

func resolveTable(
	ctx context.Context,
	source table.Table,
	options layout.TableOptions,
	loc *time.Location,
	preview bool,
) (*TableView, [][]any, error) {
	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, nil, err
	}

	columns, err := projectColumns(options.Columns, source.Columns, index)
	if err != nil {
		return nil, nil, err
	}

	rows, err := sortTableRows(ctx, source.Rows, options.Sort, index)
	if err != nil {
		return nil, nil, err
	}

	var groups []tableGroup

	if options.GroupBy != "" {
		field, found := index[options.GroupBy]
		if !found {
			return nil, nil, blockFailure(
				"Колонка группировки отсутствует во входной таблице.",
			)
		}

		spec := columnSpec(
			columns,
			field,
		).WithDefault(source.Columns[field].Type)

		rows, groups, err = groupTableRows(ctx, rows, field, spec, loc)
		if err != nil {
			return nil, nil, err
		}
	}

	totals, err := resolveTotalFields(
		options.Totals,
		source.Columns,
		index,
		columns,
	)
	if err != nil {
		return nil, nil, err
	}

	view, err := buildTableView(
		ctx,
		rows,
		columns,
		groups,
		totals,
		loc,
	)
	if err != nil {
		return nil, nil, err
	}

	if err := applyTableStyles(
		ctx, view, source.Columns, rows, index, options.Conditional,
	); err != nil {
		return nil, nil, err
	}

	view.setVisibleRows(options.Limit, preview)

	return view, rows[:view.Shown], nil
}

func indexTable(
	ctx context.Context,
	source table.Table,
) (map[string]int, error) {
	index := make(map[string]int, len(source.Columns))
	for i, column := range source.Columns {
		if _, exists := index[column.Name]; exists {
			return nil, blockFailure(
				"Во входной таблице повторяются имена колонок.",
			)
		}

		index[column.Name] = i
	}

	for _, row := range source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if len(row) != len(source.Columns) {
			return nil, blockFailure(
				"Длина строки не совпадает с числом колонок таблицы.",
			)
		}

		for i, value := range row {
			if !validTableValue(value, source.Columns[i].Type) {
				return nil, blockFailure(
					"Значение во входной таблице не соответствует типу колонки.",
				)
			}
		}
	}

	return index, nil
}

func projectColumns(
	request []layout.Column,
	source []table.Column,
	index map[string]int,
) ([]tableColumn, error) {
	if len(request) == 0 {
		request = make([]layout.Column, len(source))
		for i, column := range source {
			request[i].Field = column.Name
		}
	}

	result := make([]tableColumn, 0, len(request))
	for n, column := range request {
		i, exists := index[column.Field]
		if !exists {
			return nil, withBlockPath(
				blockFailure("Колонка вывода отсутствует во входной таблице."),
				fmt.Sprintf("/columns/%d/field", n),
			)
		}

		if column.Title == "" {
			column.Title = column.Field
		}

		spec, code, err := prepareCellFormat(column.Spec, source[i].Type)
		if err != nil {
			return nil, err
		}

		result = append(
			result,
			tableColumn{source: i, view: column, spec: spec, numFmt: code},
		)
	}

	return result, nil
}

func columnSpec(columns []tableColumn, source int) format.Spec {
	for _, column := range columns {
		if column.source == source {
			return column.view.Spec
		}
	}

	return format.Spec{}
}

func sortTableRows(
	ctx context.Context,
	input [][]any,
	request []layout.Sort,
	index map[string]int,
) ([][]any, error) {
	if len(request) == 0 {
		return input, nil
	}

	sorts := make([]tableSort, len(request))
	for i, key := range request {
		field, found := index[key.Field]
		if !found {
			return nil, blockFailure(
				"Колонка сортировки отсутствует во входной таблице.",
			)
		}

		sorts[i] = tableSort{source: field, desc: key.Desc}
	}

	rows := slices.Clone(input)
	slices.SortStableFunc(rows, func(left, right []any) int {
		for _, order := range sorts {
			result := compareTableValues(
				left[order.source],
				right[order.source],
			)
			if result != 0 {
				if order.desc {
					return -result
				}

				return result
			}
		}

		return 0
	})

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return rows, nil
}

func groupTableRows(
	ctx context.Context,
	rows [][]any,
	field int,
	spec format.Spec,
	loc *time.Location,
) ([][]any, []tableGroup, error) {
	type bucket struct {
		value any
		rows  [][]any
	}

	var buckets []bucket

	known := make(map[any]int)

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		value := row[field]
		key := table.ValueKey(value)
		i, seen := known[key]

		if !seen {
			i = len(buckets)
			known[key] = i

			buckets = append(buckets, bucket{value: value})
		}

		buckets[i].rows = append(buckets[i].rows, row)
	}

	groups := make([]tableGroup, 0, len(buckets))
	ordered := make([][]any, 0, len(rows))

	for _, item := range buckets {
		start := len(ordered)

		ordered = append(ordered, item.rows...)
		groups = append(groups, tableGroup{
			title: format.FormatValue(item.value, spec, loc),
			start: start,
			end:   len(ordered),
		})
	}

	return ordered, groups, nil
}

func buildTableView(
	ctx context.Context,
	rows [][]any,
	columns []tableColumn,
	groups []tableGroup,
	totalFields []totalField,
	loc *time.Location,
) (*TableView, error) {
	totals, err := tableTotals(ctx, rows, totalFields, loc)
	if err != nil {
		return nil, err
	}

	view := &TableView{
		Columns:  make([]layout.Column, len(columns)),
		Total:    len(rows),
		Totals:   totals,
		AllCells: make([][]Cell, len(rows)),
	}
	for i, column := range columns {
		view.Columns[i] = column.view
	}

	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		cells := make([]Cell, len(columns))
		for j, column := range columns {
			value := row[column.source]

			cells[j] = Cell{
				Raw:    value,
				Text:   format.FormatValue(value, column.spec, loc),
				NumFmt: column.numFmt,
			}
		}

		view.AllCells[i] = cells
	}

	for _, group := range groups {
		totals, err := tableTotals(
			ctx,
			rows[group.start:group.end],
			totalFields,
			loc,
		)
		if err != nil {
			return nil, err
		}

		view.Groups = append(view.Groups, Group{
			Title:    group.title,
			AllCells: view.AllCells[group.start:group.end],
			Totals:   totals,
		})
	}

	return view, nil
}

func totalLabel(count int, preview bool) string {
	unit := "строкам"
	if count%10 == 1 && count%100 != 11 {
		unit = "строке"
	}

	if preview {
		unit += " выборки"
	}

	return fmt.Sprintf("Итого по %d %s", count, unit)
}

func (view *TableView) setVisibleRows(limit *int, preview bool) {
	if len(view.Totals) != 0 {
		view.TotalLabel = totalLabel(view.Total, preview)
	}

	shown := defaultTableLimit
	if limit != nil {
		shown = min(max(*limit, 0), maxTableLimit)
	}

	view.Shown = min(shown, view.Total)
	view.Cells = view.AllCells[:view.Shown]

	if view.Shown < view.Total {
		view.LimitNote = fmt.Sprintf(
			"показано %d из %d",
			view.Shown,
			view.Total,
		)
	}

	remaining := view.Shown
	for i := range view.Groups {
		group := &view.Groups[i]
		count := min(remaining, len(group.AllCells))

		group.Cells = group.AllCells[:count]
		if count > 0 && len(group.Totals) != 0 {
			group.TotalLabel = totalLabel(len(group.AllCells), preview)
		}

		remaining -= count
	}
}
