package document

import (
	"context"
	"encoding/json/v2"
	"math"
	"strings"
	"sync"

	"prism/assets"
	"prism/internal/export/table"

	"github.com/shopspring/decimal"
)

var worldPaths = sync.OnceValues(func() (map[string]string, error) {
	var paths map[string]string

	err := json.Unmarshal([]byte(assets.World), &paths)

	return paths, err
})

func (input chartInput) geography(
	ctx context.Context,
	opts Distribution,
) ([]string, [][]any, error) {
	if opts.Kind == "geo_regions" {
		return input.regions(ctx, opts)
	}

	lon, lat := measureField(opts.X, "/x"), measureField(opts.Y, "/y")
	value := measureField(opts.Value, "/value")

	value.numeric = opts.Kind == "geo_points"

	if err := input.bind(lon, lat, value); err != nil {
		return nil, nil, err
	}

	samples := make([][]any, 0)
	for _, row := range input.source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		x, y, v := lon.value(row), lat.value(row), value.value(row)
		if x == nil || y == nil || v == nil ||
			math.Abs(numericTableValue(x)) > 180 ||
			math.Abs(numericTableValue(y)) > 90 {
			continue
		}

		if value.numeric {
			v = indicatorValue(v)
		} else {
			v = categoryLabel(v)
		}

		samples = append(samples, []any{x, y, v})
	}

	return []string{opts.X, opts.Y, opts.Value}, samples, nil
}

func (input chartInput) regions(
	ctx context.Context,
	opts Distribution,
) ([]string, [][]any, error) {
	x := categoryField(opts.X, "/x")
	value := measureField(opts.Value, "/value")

	if err := input.bind(x, value); err != nil {
		return nil, nil, err
	}

	if input.source.Columns[x.index].Type != table.String {
		return nil, nil, withBlockPath(
			blockFailure("Для кода региона нужна строковая колонка."),
			x.path,
		)
	}

	paths, err := worldPaths()
	if err != nil {
		return nil, nil, blockFailure("Не удалось загрузить карту регионов.")
	}

	var order []string

	sums := map[string]decimal.Decimal{}

	for _, row := range input.source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}

		code, ok := x.value(row).(string)
		if !ok {
			continue
		}

		code = strings.TrimSpace(code)

		n := value.value(row)

		if len(code) != 2 || n == nil {
			continue
		}

		code = strings.ToUpper(code)
		if paths[code] == "" {
			continue
		}

		if _, ok := sums[code]; !ok {
			order = append(order, code)
		}

		sums[code] = sums[code].Add(
			decimalTableValue(n, input.source.Columns[value.index].Type),
		)
	}

	samples := make([][]any, len(order))
	for i, code := range order {
		sum := sums[code]
		if !finite(sum.InexactFloat64()) {
			return nil, nil, blockFailure("Сумма выходит за диапазон числа.")
		}

		samples[i] = []any{code, distributionNumber(sum)}
	}

	return []string{opts.X, opts.Value}, samples, nil
}
