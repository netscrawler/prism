package component

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

const (
	maxBuckets = 100
	boundsKey  = "bounds"
)

// bucketError содержит готовую подсказку для поля редактора.
type bucketError string

func (e bucketError) Error() string { return string(e) }

// BucketOptions задаёт равные интервалы либо ручные пороги с подписями.
type BucketOptions struct {
	Low     *float64 `json:"low"`
	High    *float64 `json:"high"`
	Buckets *float64 `json:"buckets"`
	Bounds  *string  `json:"bounds"`
	Labels  *string  `json:"labels"`
}

// ParseFiniteNumber принимает десятичные числа в диапазоне DOUBLE.
func ParseFiniteNumber(raw string) (float64, bool) {
	n, err := strconv.ParseFloat(raw, 64)
	mantissa, _, _ := strings.Cut(strings.ToLower(raw), "e")

	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) &&
		!strings.ContainsAny(raw, "_xX") &&
		(n != 0 || !strings.ContainsAny(mantissa, "123456789"))
}

// Intervals возвращает границы и подписи. Без подписей номер равен числу
// пройденных границ, включая нижнюю и верхнюю границы всего диапазона.
func (o BucketOptions) Intervals() (bounds []float64, labels []string, field string, err error) {
	if o.Bounds != nil {
		return o.manualIntervals()
	}

	if o.Labels != nil {
		return nil, nil, "labels", bucketError("Укажите пороги для подписей.")
	}

	low, high, count := 0.0, 100.0, 10.0
	if o.Low != nil {
		low = *o.Low
	}

	if o.High != nil {
		high = *o.High
	}

	if o.Buckets != nil {
		count = *o.Buckets
	}

	if math.IsInf(low, 0) || math.IsNaN(low) {
		return nil, nil, "low", bucketError("Укажите конечную нижнюю границу.")
	}

	if math.IsInf(high, 0) || !(high > low) {
		return nil, nil, "high", bucketError(
			"Верхняя граница должна быть конечной и больше нижней.",
		)
	}

	if count < 1 || count > maxBuckets || count != math.Trunc(count) {
		return nil, nil, "buckets", bucketError(
			"Укажите целое число интервалов от 1 до 100.",
		)
	}

	// Округляем только готовые границы, чтобы три шага по 0.1 дали 0.3.
	start, _ := new(big.Rat).SetString(strconv.FormatFloat(low, 'g', -1, 64))
	end, _ := new(big.Rat).SetString(strconv.FormatFloat(high, 'g', -1, 64))
	step := new(big.Rat).Sub(end, start)
	step.Quo(step, big.NewRat(int64(count), 1))

	bounds = make([]float64, int(count)+1)
	for i := range bounds {
		bounds[i], _ = start.Float64()
		if i > 0 && bounds[i] <= bounds[i-1] {
			return nil, nil, "buckets", bucketError(
				"Границы совпадают. Уменьшите число интервалов или расширьте диапазон.",
			)
		}

		start.Add(start, step)
	}

	return bounds, nil, "", nil
}

func (o BucketOptions) manualIntervals() ([]float64, []string, string, error) {
	if o.Low != nil || o.High != nil || o.Buckets != nil {
		return nil, nil, boundsKey, bucketError(
			"Для ручных порогов уберите настройки равных интервалов.",
		)
	}

	parts := strings.SplitN(*o.Bounds, ",", maxBuckets+1)
	if len(parts) > maxBuckets {
		return nil, nil, boundsKey, bucketError("Допустимо до 100 порогов.")
	}

	bounds := make([]float64, len(parts))
	for i, part := range parts {
		n, ok := ParseFiniteNumber(strings.TrimSpace(part))
		if !ok || i > 0 && n <= bounds[i-1] {
			return nil, nil, boundsKey, bucketError(
				"Перечислите через запятую возрастающие числа. Для дробей используйте точку.",
			)
		}

		bounds[i] = n
		parts[i] = strconv.FormatFloat(n, 'f', -1, 64)
	}

	if o.Labels != nil {
		labels := strings.SplitN(*o.Labels, ",", len(bounds)+2)
		for i, s := range labels {
			labels[i] = strings.TrimSpace(s)
			if len(labels) != len(bounds)+1 || labels[i] == "" ||
				strings.ContainsRune(s, 0) {
				return nil, nil, "labels", bucketError(
					"Укажите через запятую по одной непустой подписи для каждого интервала.",
				)
			}
		}

		return bounds, labels, "", nil
	}

	labels := make([]string, len(bounds)+1)

	labels[0] = "<" + parts[0]

	for i := 1; i < len(parts); i++ {
		labels[i] = parts[i-1] + "–" + parts[i]
	}

	labels[len(parts)] = "≥" + parts[len(parts)-1]

	return bounds, labels, "", nil
}
