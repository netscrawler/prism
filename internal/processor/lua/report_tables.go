package lua

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"prism/internal/export/table"

	luaEngine "github.com/yuin/gopher-lua"
)

const (
	columnsField = "columns"
	rowsField    = "rows"
	nameField    = "name"
	typeField    = "type"

	maxExactLuaInteger = 1 << 53
)

// tablesToLua передаёт порядок колонок, позиционные строки и записи по именам полей.
func tablesToLua(
	ls *luaEngine.LState,
	inputs map[string]*table.Table,
) *luaEngine.LTable {
	result := ls.NewTable()
	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		data := inputs[name]
		columns := ls.CreateTable(len(data.Columns), 0)

		for _, column := range data.Columns {
			def := ls.CreateTable(0, 2)
			def.RawSetString(nameField, luaEngine.LString(column.Name))
			def.RawSetString(typeField, luaEngine.LString(column.Type))
			columns.Append(def)
		}

		rows := ls.CreateTable(len(data.Rows), 0)
		records := ls.CreateTable(len(data.Rows), 0)

		for _, values := range data.Rows {
			row := ls.CreateTable(len(values), 0)
			record := ls.CreateTable(0, len(values))

			for i, value := range values {
				cell := tableCellToLua(ls, data.Columns[i].Type, value)
				row.RawSetInt(i+1, cell)
				record.RawSetString(data.Columns[i].Name, cell)
			}

			rows.Append(row)
			records.Append(record)
		}

		entry := ls.CreateTable(0, 3)
		entry.RawSetString(columnsField, columns)
		entry.RawSetString(rowsField, rows)
		entry.RawSetString("records", records)
		result.RawSetString(name, entry)
	}

	return result
}

// tableCellToLua передаёт типизированное значение без потери точности.
func tableCellToLua(
	ls *luaEngine.LState,
	kind table.Type,
	value any,
) luaEngine.LValue {
	switch cell := value.(type) {
	case time.Time:
		if kind == table.Date {
			return luaEngine.LString(cell.Format(time.DateOnly))
		}

		return luaEngine.LString(cell.UTC().Format(time.RFC3339Nano))

	case time.Duration:
		return luaEngine.LString(cell.String())
	}

	if cell, ok := table.ValueKey(value).(int64); ok &&
		(cell < -maxExactLuaInteger || cell > maxExactLuaInteger) {
		return luaEngine.LString(strconv.FormatInt(cell, 10))
	}

	return goValueToLua(ls, value)
}

// У графа нет ограничений пробы, поэтому для него бюджет nil.
type trialBudget struct {
	done  <-chan struct{}
	cells int
	bytes int
}

// Проверяем растущий прямоугольник до выделения строк. Списываем его один раз за таблицу.
func (b *trialBudget) fits(rows, columns int) bool {
	if b == nil {
		return true
	}

	select {
	case <-b.done:
		return false
	default:
		return max(rows, 1)*max(columns, 1) <= b.cells
	}
}

// Повторные ссылки Lua на одну строку станут отдельными копиями в JSON.
func (b *trialBudget) takeString(value luaEngine.LValue) bool {
	if b == nil {
		return true
	}

	if text, ok := value.(luaEngine.LString); ok {
		b.bytes -= len(text)
	}

	return b.bytes >= 0
}

// tablesFromLua читает именованные таблицы с явными колонками или массивы записей.
func tablesFromLua(
	value luaEngine.LValue,
	limits *trialBudget,
) (map[string]*table.Table, error) {
	outputs, ok := value.(*luaEngine.LTable)
	if !ok {
		return nil, errors.New("expected a table of named outputs")
	}

	result := make(map[string]*table.Table)

	for key, value := outputs.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = outputs.Next(key) {
		name, named := key.(luaEngine.LString)
		entry, tabular := value.(*luaEngine.LTable)

		if !named || name == "" || !tabular {
			return nil, errors.New(
				"expected a non-empty output name and a table",
			)
		}

		if !limits.fits(0, 0) || !limits.takeString(name) {
			return nil, ErrTrialOutputLimit
		}

		var (
			data *table.Table
			err  error
		)

		if entry.RawGetString(columnsField) != luaEngine.LNil ||
			entry.RawGetString(rowsField) != luaEngine.LNil {
			data, err = typedTable(entry, limits)
		} else {
			data, err = recordTable(entry, limits)
		}

		if err != nil {
			return nil, fmt.Errorf("output %q: %w", name, err)
		}

		if limits != nil {
			limits.cells -= max(len(data.Rows), 1) * max(len(data.Columns), 1)
		}

		result[string(name)] = data
	}

	return result, nil
}

func typedTable(
	entry *luaEngine.LTable,
	limits *trialBudget,
) (*table.Table, error) {
	defs, ok := entry.RawGetString(columnsField).(*luaEngine.LTable)
	if !ok {
		return nil, errors.New("expected a columns array")
	}

	rows, ok := entry.RawGetString(rowsField).(*luaEngine.LTable)
	if !ok {
		return nil, errors.New("expected a rows array")
	}

	columns, err := typedColumns(defs, limits)
	if err != nil {
		return nil, err
	}

	result := &table.Table{Columns: columns}

	for key, value := rows.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = rows.Next(key) {
		row, ok := value.(*luaEngine.LTable)
		if !ok || key != luaEngine.LNumber(len(result.Rows)+1) {
			return nil, errors.New("expected a dense array of rows")
		}

		if !limits.fits(len(result.Rows)+1, len(columns)) {
			return nil, ErrTrialOutputLimit
		}

		cells, err := typedRow(row, columns, limits)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", len(result.Rows)+1, err)
		}

		result.Rows = append(result.Rows, cells)
	}

	return result, nil
}

func typedColumns(
	defs *luaEngine.LTable,
	limits *trialBudget,
) ([]table.Column, error) {
	var columns []table.Column

	seen := make(map[string]bool)

	for key, value := defs.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = defs.Next(key) {
		def, ok := value.(*luaEngine.LTable)
		if !ok || key != luaEngine.LNumber(len(columns)+1) {
			return nil, errors.New(
				"expected a dense array of column definitions",
			)
		}

		name, ok := def.RawGetString(nameField).(luaEngine.LString)
		if !ok || name == "" || seen[string(name)] {
			return nil, errors.New("expected unique non-empty column names")
		}

		if !limits.fits(0, len(columns)+1) || !limits.takeString(name) {
			return nil, ErrTrialOutputLimit
		}

		typeName, ok := def.RawGetString(typeField).(luaEngine.LString)
		if !ok {
			return nil, fmt.Errorf("expected a type for column %q", name)
		}

		kind := table.Type(typeName)
		if _, ok := typedCell(luaEngine.LNil, kind); !ok {
			return nil, fmt.Errorf("unknown type for column %q", name)
		}

		seen[string(name)] = true
		columns = append(columns, table.Column{Name: string(name), Type: kind})
	}

	return columns, nil
}

func typedRow(
	row *luaEngine.LTable,
	columns []table.Column,
	limits *trialBudget,
) ([]any, error) {
	cells := make([]any, len(columns))
	for key, value := row.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = row.Next(key) {
		index, ok := key.(luaEngine.LNumber)
		if !ok || index < 1 || index > luaEngine.LNumber(len(columns)) ||
			math.Trunc(float64(index)) != float64(index) {
			return nil, errors.New("cell outside the declared columns")
		}

		if !limits.takeString(value) {
			return nil, ErrTrialOutputLimit
		}

		column := columns[int(index)-1]
		cell, ok := typedCell(value, column.Type)

		if !ok {
			return nil, fmt.Errorf(
				"expected %s in column %q",
				column.Type,
				column.Name,
			)
		}

		cells[int(index)-1] = cell
	}

	return cells, nil
}

func typedCell(value luaEngine.LValue, kind table.Type) (any, bool) {
	switch kind {
	case table.String,
		table.Integer,
		table.Number,
		table.Boolean,
		table.Date,
		table.DateTime,
		table.Duration:
	default:
		return nil, false
	}

	if value == luaEngine.LNil {
		return nil, true
	}

	str, textual := value.(luaEngine.LString)
	number, numeric := value.(luaEngine.LNumber)

	switch kind {
	case table.String:
		return string(str), textual
	case table.Boolean:
		flag, ok := value.(luaEngine.LBool)

		return bool(flag), ok

	case table.Integer:
		if textual {
			integer, err := strconv.ParseInt(string(str), 10, 64)

			return integer, err == nil
		}

		integer, ok := luaInteger(float64(number))

		return integer, numeric && ok

	case table.Number:
		return float64(
				number,
			), numeric && !math.IsNaN(float64(number)) &&
				!math.IsInf(float64(number), 0)

	case table.Date:
		return parseTime(time.DateOnly, str, textual)
	case table.DateTime:
		return parseTime(time.RFC3339Nano, str, textual)
	case table.Duration:
		duration, err := time.ParseDuration(string(str))

		return duration, textual && err == nil

	default:
		return nil, false
	}
}

func parseTime(
	layout string,
	value luaEngine.LString,
	textual bool,
) (time.Time, bool) {
	parsed, err := time.Parse(layout, string(value))

	return parsed, textual && err == nil
}

func recordTable(
	entry *luaEngine.LTable,
	limits *trialBudget,
) (*table.Table, error) {
	var (
		rows  []map[string]any
		order []string
	)

	seen := make(map[string]bool)

	for key, value := entry.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = entry.Next(key) {
		record, ok := value.(*luaEngine.LTable)
		if !ok || key != luaEngine.LNumber(len(rows)+1) {
			return nil, errors.New("expected a dense array of records")
		}

		if !limits.fits(len(rows)+1, len(order)) {
			return nil, ErrTrialOutputLimit
		}

		row := make(map[string]any)

		for key, value := record.Next(luaEngine.LNil); key != luaEngine.LNil; key, value = record.Next(key) {
			name, ok := key.(luaEngine.LString)
			if !ok || name == "" {
				return nil, errors.New("expected non-empty record field names")
			}

			if !limits.takeString(value) {
				return nil, ErrTrialOutputLimit
			}

			cell, err := scalarRecordCell(value)
			if err != nil {
				return nil, err
			}

			row[string(name)] = cell
			if !seen[string(name)] {
				if !limits.fits(len(rows)+1, len(order)+1) ||
					!limits.takeString(name) {
					return nil, ErrTrialOutputLimit
				}

				order = append(order, string(name))
				seen[string(name)] = true
			}
		}

		rows = append(rows, row)
	}

	return table.FromMaps(rows, order)
}

func scalarRecordCell(value luaEngine.LValue) (any, error) {
	switch value := value.(type) {
	case luaEngine.LString:
		return string(value), nil
	case luaEngine.LBool:
		return bool(value), nil
	case luaEngine.LNumber:
		if integer, ok := luaInteger(float64(value)); ok {
			return integer, nil
		}

		return float64(value), nil

	default:
		return nil, errors.New("expected a scalar cell value")
	}
}

func luaInteger(value float64) (int64, bool) {
	if value >= math.MinInt64 && value < math.MaxInt64 &&
		math.Trunc(value) == value {
		return int64(value), true
	}

	return 0, false
}
