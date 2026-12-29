package document

import (
	"context"
	"fmt"
	"math"
	"slices"

	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

// Distribution задаёт колонки наблюдения и число интервалов гистограммы.
type Distribution struct {
	Kind, X, Y, Size, Value string
	Bins                    int
}

// ResolveDistribution готовит общие для диаграммы и таблицы значения.
func ResolveDistribution(
	ctx context.Context,
	source table.Table,
	opts Distribution,
) ([]string, [][]any, error) {
	if len(source.Rows) > maxChartPoints {
		return nil, nil, chartLimit()
	}

	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, nil, err
	}

	input := chartInput{source: source, index: index}
	x, y := measureField(opts.X, "/x"), measureField(opts.Y, "/y")

	var extra *chartField

	columns := []string{opts.X, opts.Y}

	switch opts.Kind {
	case "map", "geo_points", "geo_regions":
		return input.geography(ctx, opts)

	case "bubble":
		extra = measureField(opts.Size, "/size")
		columns = append(columns, opts.Size)

	case "heatmap", "treemap", "sankey":
		return input.weightedPairs(ctx, opts)

	case "waterfall":
		x.numeric = false

		columns = append(columns, "Накопленная сумма")

	case "boxplot":
		x.numeric = false
		columns = []string{opts.X, "Минимум", "Q1", "Медиана", "Q3", "Максимум"}

	case "histogram":
		if opts.Bins < 1 || opts.Bins > 100 {
			return nil, nil, blockFailure(
				"Число интервалов должно быть от 1 до 100.",
			)
		}

		x = nil
		columns = []string{"От", "До", "Частота"}

	case "scatter":
	default:
		return nil, nil, blockFailure("Неизвестный вид распределения.")
	}

	if err := input.bind(x, y, extra); err != nil {
		return nil, nil, err
	}

	samples := make([][]any, 0)

	var (
		values []decimal.Decimal
		order  []string
	)

	groups := map[string][]decimal.Decimal{}

	for _, row := range source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		a, b, c := x.value(row), y.value(row), extra.value(row)
		if x != nil && a == nil || b == nil || extra != nil && c == nil {
			continue
		}

		switch opts.Kind {
		case "scatter":
			samples = append(
				samples,
				[]any{indicatorValue(a), indicatorValue(b)},
			)

		case "bubble":
			samples = append(
				samples,
				[]any{indicatorValue(a), indicatorValue(b), indicatorValue(c)},
			)

		case "histogram":
			values = append(
				values,
				decimalTableValue(b, source.Columns[y.index].Type),
			)

		default:
			group := categoryLabel(a)
			if groups[group] == nil {
				order = append(order, group)
			}

			groups[group] = append(
				groups[group],
				decimalTableValue(b, source.Columns[y.index].Type),
			)
		}
	}

	if len(values) > 0 {
		samples = histogram(values, opts.Bins)
	}

	total := decimal.Zero
	for _, name := range order {
		group := groups[name]
		if opts.Kind == "boxplot" {
			samples = append(samples, boxplot(name, group))

			continue
		}

		change := decimal.Sum(group[0], group[1:]...)

		total = total.Add(change)

		if !finite(change.InexactFloat64()) || !finite(total.InexactFloat64()) {
			return nil, nil, blockFailure("Сумма выходит за диапазон числа.")
		}

		samples = append(samples, []any{
			name, distributionNumber(change), distributionNumber(total),
		})
	}

	return columns, samples, nil
}

func (input chartInput) pairSums(
	ctx context.Context,
	opts Distribution,
) ([][2]string, map[[2]string]decimal.Decimal, error) {
	x := categoryField(opts.X, "/x")
	y := categoryField(opts.Y, "/y")
	value := measureField(opts.Value, "/value")

	if err := input.bind(x, y, value); err != nil {
		return nil, nil, err
	}

	var order [][2]string

	sums := make(map[[2]string]decimal.Decimal)

	for _, row := range input.source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		a, b, c := x.value(row), y.value(row), value.value(row)
		if a == nil || b == nil || c == nil {
			continue
		}

		weight := decimalTableValue(c, input.source.Columns[value.index].Type)
		if opts.Kind != "heatmap" && opts.Kind != "pivot" &&
			weight.IsNegative() {
			return nil, nil, blockFailure("Вес не может быть отрицательным.")
		}

		key := [2]string{categoryLabel(a), categoryLabel(b)}
		if _, ok := sums[key]; !ok {
			if len(order) == maxChartPoints {
				return nil, nil, chartLimit()
			}

			order = append(order, key)
		}

		sums[key] = sums[key].Add(weight)
	}

	return order, sums, nil
}

func (input chartInput) weightedPairs(
	ctx context.Context,
	opts Distribution,
) ([]string, [][]any, error) {
	order, sums, err := input.pairSums(ctx, opts)
	if err != nil {
		return nil, nil, err
	}

	samples := make([][]any, len(order))

	var edges []ChartPoint

	for i, pair := range order {
		sum := sums[pair]
		if !finite(sum.InexactFloat64()) {
			return nil, nil, blockFailure("Сумма выходит за диапазон числа.")
		}

		samples[i] = []any{pair[0], pair[1], distributionNumber(sum)}
		if opts.Kind == "sankey" {
			edges = append(
				edges,
				ChartPoint{
					Source: pair[0],
					Target: pair[1],
					Value:  samples[i][2],
				},
			)
		}
	}

	if len(edges) > 0 {
		if err := checkChartHierarchy(
			edges,
			layout.ChartKindSankey,
		); err != nil {
			return nil, nil, err
		}
	}

	return []string{opts.X, opts.Y, opts.Value}, samples, nil
}

func boxplot(name string, group []decimal.Decimal) []any {
	slices.SortFunc(group, decimal.Decimal.Cmp)

	row := make([]any, 6)

	row[0] = name

	for q := range 5 {
		position := (len(group) - 1) * q
		left := position / 4
		right := min(left+1, len(group)-1)

		row[q+1] = interpolate(group[left], group[right], position%4, 4)
	}

	return row
}

func categoryLabel(value any) string {
	key := table.ValueKey(value)
	if key == 0.0 {
		return "0"
	}

	return fmt.Sprint(key)
}

// Сохраняем различимые границы и статистики в таблице браузера.
func distributionNumber(value decimal.Decimal) any {
	n := value.InexactFloat64()
	if math.Abs(n) > maxSafeJSInteger || !decimal.NewFromFloat(n).Equal(value) {
		return value.String()
	}

	return n
}

func interpolate(a, b decimal.Decimal, i, n int) any {
	sum := a.Mul(decimal.NewFromInt(int64(n - i))).
		Add(b.Mul(decimal.NewFromInt(int64(i))))
	precision := max(0, -sum.Exponent()) + 18

	return distributionNumber(
		sum.DivRound(decimal.NewFromInt(int64(n)), precision),
	)
}

func histogram(values []decimal.Decimal, bins int) [][]any {
	lo := slices.MinFunc(values, decimal.Decimal.Cmp)
	hi := slices.MaxFunc(values, decimal.Decimal.Cmp)

	if lo.Equal(hi) {
		bins = 1
	}

	edges := make([]any, bins+1)
	for i := range edges {
		edges[i] = interpolate(lo, hi, i, bins)
	}

	counts := make([]int, bins)
	if bins == 1 {
		counts[0] = len(values)
	} else {
		span := hi.Sub(lo)
		n := decimal.NewFromInt(int64(bins))

		for _, value := range values {
			position, _ := value.Sub(lo).Mul(n).QuoRem(span, 0)
			counts[min(position.IntPart(), int64(bins-1))]++
		}
	}

	rows := make([][]any, bins)
	for i, count := range counts {
		rows[i] = []any{edges[i], edges[i+1], count}
	}

	return rows
}
