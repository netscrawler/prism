package document

import (
	"context"
	"strings"

	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

// ResolvePivot суммирует полные наблюдения до форматирования ячеек и итогов.
func ResolvePivot(
	ctx context.Context,
	source table.Table,
	opts Distribution,
) ([]string, [][]string, error) {
	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, nil, err
	}

	input := chartInput{source: source, index: index}

	order, sums, err := input.pairSums(ctx, opts)
	if err != nil {
		return nil, nil, err
	}

	var labels []string

	columns := []string{opts.X}
	seenX, seenY := map[string]bool{}, map[string]bool{}

	for _, key := range order {
		if !seenX[key[0]] {
			labels = append(labels, key[0])
			seenX[key[0]] = true
		}

		if !seenY[key[1]] {
			columns = append(columns, key[1])
			seenY[key[1]] = true
		}
	}

	if len(labels)*len(seenY) > maxChartPoints {
		return nil, nil, chartLimit()
	}

	const total = "Итого"

	columns = append(columns, total)

	rows := make([][]string, 0, len(labels)+1)

	if len(labels) == 0 {
		return columns, rows, nil
	}

	totals := make([]decimal.Decimal, len(columns))
	last := len(columns) - 1

	for _, label := range labels {
		row := make([]string, len(columns))

		row[0] = label

		sum := decimal.Zero

		for i := 1; i < last; i++ {
			value, ok := sums[[2]string{label, columns[i]}]
			if !ok {
				row[i] = "—"

				continue
			}

			row[i] = pivotNumber(value)
			sum = sum.Add(value)
			totals[i] = totals[i].Add(value)
		}

		row[last] = pivotNumber(sum)
		totals[last] = totals[last].Add(sum)

		rows = append(rows, row)
	}

	footer := []string{total}
	for _, value := range totals[1:] {
		footer = append(footer, pivotNumber(value))
	}

	return columns, append(rows, footer), nil
}

func pivotNumber(value decimal.Decimal) string {
	return strings.Replace(value.String(), ".", ",", 1)
}

// ThresholdStatuses сравнивает исходные значения видимых строк обычной таблицы.
func (view *TableView) ThresholdStatuses(
	columns []table.Column,
	field string,
	warning, critical *float64,
) (int, []string, error) {
	for i, column := range columns {
		if column.Name != field || !numericTableColumn(column.Type) {
			continue
		}

		statuses := make([]string, len(view.Cells))
		for j, row := range view.Cells {
			if row[i].Raw == nil {
				statuses[j] = "missing"

				continue
			}

			value := decimalTableValue(row[i].Raw, column.Type)
			switch {
			case critical != nil && value.GreaterThanOrEqual(decimal.NewFromFloat(*critical)):
				statuses[j] = "critical"
			case warning != nil && value.GreaterThanOrEqual(decimal.NewFromFloat(*warning)):
				statuses[j] = "warning"
			default:
				statuses[j] = "normal"
			}
		}

		return i, statuses, nil
	}

	return 0, nil, blockFailure(
		"Для сравнения с порогами нужна числовая колонка.",
	)
}
