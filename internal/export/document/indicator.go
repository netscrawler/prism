package document

import (
	"context"
	"strconv"

	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

const (
	maxSafeJSInteger = 1<<53 - 1
)

// Целые за пределами безопасного диапазона JavaScript передаём без округления.
func indicatorValue(value any) any {
	if n, ok := table.ValueKey(value).(int64); ok &&
		(n < -maxSafeJSInteger || n > maxSafeJSInteger) {
		return strconv.FormatInt(n, 10)
	}

	return value
}

// Indicator хранит последнее число, изменение KPI или ряд мини-графика с пропусками.
type Indicator struct {
	Value  any   `json:"value"`
	Delta  any   `json:"delta,omitzero"`
	Values []any `json:"values,omitzero"`
}

// ResolveIndicator использует порядок исходных строк без дополнительной сортировки.
func ResolveIndicator(
	ctx context.Context,
	source table.Table,
	kind, field string,
) (*Indicator, error) {
	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, err
	}

	column, found := index[field]
	if !found || !numericTableColumn(source.Columns[column].Type) {
		return nil, blockFailure("Показатель требует числовую колонку.")
	}

	view := &Indicator{}
	if kind == "sparkline" {
		view.Values = make([]any, len(source.Rows))
	}

	var previous any

	for i, row := range source.Rows {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		if value := row[column]; value != nil {
			previous, view.Value = view.Value, value
			if view.Values != nil {
				view.Values[i] = indicatorValue(value)
			}
		}
	}

	if kind == "kpi" && previous != nil {
		typ := source.Columns[column].Type
		base := decimalTableValue(previous, typ)
		delta := decimalTableValue(view.Value, typ).Sub(base)

		if typ == table.Integer &&
			delta.Abs().GreaterThan(decimal.NewFromInt(maxSafeJSInteger)) {
			view.Delta = delta.String()
		} else {
			view.Delta, err = numericDelta(delta, typ)
			if err != nil {
				return nil, err
			}
		}
	}

	view.Value = indicatorValue(view.Value)

	return view, nil
}
