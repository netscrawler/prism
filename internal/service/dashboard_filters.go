package service

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"time"

	"prism/internal/auth"
	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

const (
	dashboardPeriod = "period"
)

// DashboardFilterField описывает поле зрителя без источников и имён колонок.
type DashboardFilterField struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Scope     string   `json:"scope"`
	Target    string   `json:"target,omitempty"`
	Exclude   []string `json:"exclude,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
}

func dashboardFilterFields(
	variables []dsl.DashboardVariable,
) []DashboardFilterField {
	fields := make([]DashboardFilterField, len(variables))
	for i, v := range variables {
		fields[i] = DashboardFilterField{
			ID:        v.ID,
			Type:      v.Type,
			Scope:     v.Scope,
			Target:    v.Target,
			Exclude:   v.Exclude,
			DependsOn: slices.Sorted(maps.Keys(v.DependsOn)),
		}
	}

	return fields
}

type dashboardMatch func(any) bool

func filterDashboard(
	doc dsl.Dashboard,
	query DashboardQuery,
	panels, sources map[string]DashboardPanelResult,
) (map[string][]string, error) {
	order, _ := doc.VariableOrder() // Документ проверен при сохранении.
	options := map[string][]string{}
	active := map[string]dashboardMatch{}
	targets := map[string]map[string]string{}

	apply := func(v dsl.DashboardVariable, match dashboardMatch) {
		active[v.ID] = match
		for _, panel := range doc.VariablePanels(v) {
			if targets[panel] == nil {
				targets[panel] = map[string]string{}
			}

			targets[panel][v.ID] = v.Column
		}
	}

	for _, i := range order {
		v := doc.Variables[i]
		list := v.Options

		if v.Source != nil {
			list = dashboardOptions(sources[v.ID].Data, v, active)
		}

		if list != nil {
			options[v.ID] = list
		}

		raw, ok := query.Values[v.ID]
		if !ok {
			continue
		}

		match := dashboardPredicate(v.Type, raw, list)
		if match == nil {
			return nil, invalidDashboardValue(v.ID)
		}

		if v.Source != nil && list == nil {
			// Сбой списка блокирует только зависимые от выбора строки.
			match = nil
		}

		apply(v, match)
	}

	for id := range query.Values {
		if _, ok := active[id]; !ok {
			return nil, invalidDashboardValue(id)
		}
	}

	// Значение экземпляра сужает строки, но не варианты зависимых фильтров.
	if r := query.Repeat; r != nil {
		if r.Value == nil || !slices.Contains(options[r.ID], *r.Value) {
			return nil, invalidDashboardRepeat()
		}

		if selected := active[r.ID]; selected != nil && !selected(*r.Value) {
			return nil, invalidDashboardRepeat()
		}

		for _, v := range doc.Variables {
			if v.ID == r.ID {
				apply(
					v,
					func(cell any) bool { return fmt.Sprint(cell) == *r.Value },
				)

				break
			}
		}
	}

	for id, columns := range targets {
		panel := panels[id]
		if panel.Data == nil {
			continue
		}

		panel.Data = dashboardRows(panel.Data, columns, active)
		if panel.Data == nil {
			panel = DashboardPanelResult{Error: dashboardPanelError}
		}

		panels[id] = panel
	}

	return options, nil
}

func invalidDashboardRepeat() error {
	return &auth.ValidationError{
		Field:   "repeat",
		Code:    "invalid_variable",
		Message: "Проверьте значение для повторения панели или группы.",
	}
}

func invalidDashboardValue(id string) error {
	return &auth.ValidationError{
		Field:   "values" + string(jsontext.Pointer("").AppendToken(id)),
		Code:    "invalid_variable",
		Message: "Проверьте значение фильтра.",
	}
}

func dashboardColumn(data *table.Table, name string) int {
	return slices.IndexFunc(
		data.Columns,
		func(c table.Column) bool { return c.Name == name },
	)
}

func dashboardRows(
	data *table.Table,
	columns map[string]string,
	active map[string]dashboardMatch,
) *table.Table {
	type condition struct {
		index int
		match dashboardMatch
	}

	var conditions []condition

	for id, name := range columns {
		match, ok := active[id]
		if !ok {
			continue
		}

		index := dashboardColumn(data, name)
		if match == nil || index < 0 {
			return nil
		}

		conditions = append(conditions, condition{index, match})
	}

	if len(conditions) == 0 {
		return data
	}

	result := &table.Table{Columns: data.Columns, Rows: make([][]any, 0)}

rows:
	for _, row := range data.Rows {
		for _, c := range conditions {
			if c.index >= len(row) {
				return nil
			}

			if row[c.index] == nil || !c.match(row[c.index]) {
				continue rows
			}
		}

		result.Rows = append(result.Rows, row)
	}

	return result
}

func dashboardOptions(
	data *table.Table,
	v dsl.DashboardVariable,
	active map[string]dashboardMatch,
) []string {
	if data == nil {
		return nil
	}

	index := dashboardColumn(data, v.OptionColumn)
	rows := dashboardRows(data, v.DependsOn, active)

	if index < 0 || rows == nil {
		return nil
	}

	result := []string{}
	seen := map[string]bool{}

	for _, row := range rows.Rows {
		if index >= len(row) {
			return nil
		}

		if row[index] == nil {
			continue
		}

		text := fmt.Sprint(row[index])
		if !seen[text] {
			seen[text] = true
			result = append(result, text)
		}
	}

	return result
}

func dashboardPredicate(
	kind string,
	raw json.RawMessage,
	options []string,
) dashboardMatch {
	var value any

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	if !json.Valid(raw) || decoder.Decode(&value) != nil {
		return nil
	}

	switch kind {
	case "text":
		if text, ok := value.(string); ok {
			return func(cell any) bool { return cell == text }
		}

	case "toggle":
		if on, ok := value.(bool); ok {
			return func(cell any) bool { return cell == on }
		}

	case "single", "multi":
		return dashboardChoice(kind, value, options)
	case "date", dashboardPeriod, "range", "number":
		low, high := value, value
		if kind == "range" || kind == dashboardPeriod {
			pair, ok := value.([]any)
			if !ok || len(pair) != 2 {
				return nil
			}

			low, high = pair[0], pair[1]
		}

		if kind == "date" || kind == dashboardPeriod {
			return dashboardDates(low, high)
		}

		return dashboardNumbers(low, high)
	}

	return nil
}

func dashboardChoice(kind string, value any, options []string) dashboardMatch {
	values, ok := value.([]any)
	if kind == "single" {
		values = []any{value}
	} else if !ok || len(values) == 0 {
		return nil
	}

	allowed := map[string]bool{}
	for _, o := range options {
		allowed[o] = true
	}

	selected := map[string]bool{}
	for _, v := range values {
		item, ok := v.(string)
		if !ok || options != nil && !allowed[item] {
			return nil
		}

		selected[item] = true
	}

	return func(cell any) bool { return selected[fmt.Sprint(cell)] }
}

func dashboardDates(low, high any) dashboardMatch {
	start, ok := low.(string)
	end, valid := high.(string)

	if !ok || !valid {
		return nil
	}

	if _, err := time.Parse(time.DateOnly, start); err != nil {
		return nil
	}

	if _, err := time.Parse(time.DateOnly, end); err != nil || start > end {
		return nil
	}

	return func(cell any) bool {
		day, ok := cell.(time.Time)
		if !ok {
			return false
		}

		date := day.Format(time.DateOnly)

		return start <= date && date <= end
	}
}

func dashboardBound(value any) (decimal.Decimal, float64, bool) {
	n, ok := value.(json.Number)
	if !ok {
		return decimal.Zero, 0, false
	}

	f, err := n.Float64()
	if err != nil {
		return decimal.Zero, 0, false
	}

	// Как в duck.parseDecimal, ограничиваем размер при выравнивании экспонент.
	const limit = 1024

	d, err := decimal.NewFromString(n.String())

	return d, f, err == nil && d.Exponent() >= -limit && d.Exponent() <= limit
}

func dashboardNumbers(low, high any) dashboardMatch {
	start, minFloat, ok := dashboardBound(low)
	end, maxFloat, valid := dashboardBound(high)

	if !ok || !valid || start.GreaterThan(end) {
		return nil
	}

	lowInt, highInt := start.Ceil(), end.Floor()

	return func(cell any) bool {
		switch n := table.ValueKey(cell).(type) {
		case int64:
			v := decimal.NewFromInt(n)

			return !v.LessThan(lowInt) && !v.GreaterThan(highInt)

		case float64:
			return minFloat <= n && n <= maxFloat
		}

		return false
	}
}
