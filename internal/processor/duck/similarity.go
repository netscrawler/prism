package duck

import (
	"cmp"
	"context"
	"database/sql/driver"
	"errors"
	"strconv"
	"unicode/utf8"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

const (
	levenshtein         = "levenshtein"
	damerau             = "damerau_levenshtein"
	maxSimilarityLength = 1024
)

// SimilarityRule задаёт сравнение двух текстовых полей одной строки.
type SimilarityRule struct {
	Table        string `json:"table"`
	LeftColumn   string `json:"left_column"`
	RightColumn  string `json:"right_column"`
	Algorithm    string `json:"algorithm"`
	OutputColumn string `json:"output_column"`
}

// AddedColumn возвращает имя поля, добавляемого справа.
func (rule SimilarityRule) AddedColumn() string {
	if rule.OutputColumn != "" {
		return rule.OutputColumn
	}

	algorithm := cmp.Or(rule.Algorithm, levenshtein)

	return rule.LeftColumn + "_" + rule.RightColumn + "_" + algorithm + "_score"
}

// Similarity вычисляет метрику по кодовым точкам Unicode без нормализации.
func (s *Session) Similarity(
	ctx context.Context,
	name, source string,
	rule SimilarityRule,
) (*table.Table, error) {
	left := quoteIdentifier(rule.LeftColumn)
	right := quoteIdentifier(rule.RightColumn)

	a, b, err := s.comparisonTypes(ctx, source, left, right)
	if err != nil {
		return nil, err
	}

	if a != typeVarchar || b != typeVarchar {
		return nil, errors.New("duckdb: expected two text fields")
	}

	algorithm := cmp.Or(rule.Algorithm, levenshtein)

	var result duckdb.Type

	switch algorithm {
	case levenshtein, damerau:
		result = duckdb.TYPE_BIGINT
	case "jaccard", "jaro_winkler":
		result = duckdb.TYPE_DOUBLE
	default:
		return nil, errors.New("duckdb: invalid similarity algorithm")
	}

	inputType, err := duckdb.NewTypeInfo(duckdb.TYPE_VARCHAR)
	if err != nil {
		return nil, err
	}

	outputType, err := duckdb.NewTypeInfo(result)
	if err != nil {
		return nil, err
	}

	s.expressionID++

	fn := "prism_similarity_" + strconv.Itoa(s.expressionID)
	f := &similarityFunc{
		algorithm: algorithm,
		cancelled: ctx.Done(),
		config: duckdb.ScalarFuncConfig{
			InputTypeInfos:      []duckdb.TypeInfo{inputType, inputType},
			ResultTypeInfo:      outputType,
			SpecialNullHandling: true,
		},
	}

	if err := duckdb.RegisterScalarUDF(s.conn, fn, f); err != nil {
		return nil, err
	}

	score := fn + "(" + left + ", " + right + ") AS " + quoteIdentifier(
		rule.AddedColumn(),
	)
	query := "SELECT *, " + score + " FROM memory.main." + quoteIdentifier(
		source,
	)

	return s.materialize(ctx, name, query, nil, false)
}

type similarityFunc struct {
	algorithm string
	config    duckdb.ScalarFuncConfig
	cancelled <-chan struct{}
}

func (f *similarityFunc) Config() duckdb.ScalarFuncConfig { return f.config }

func (f *similarityFunc) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: f.row}
}

func (f *similarityFunc) row(args []driver.Value) (any, error) {
	select {
	case <-f.cancelled:
		return nil, context.Canceled
	default:
	}

	// Проверяем оба значения даже при NULL с другой стороны.
	left, hasLeft := args[0].(string)
	right, hasRight := args[1].(string)

	for _, value := range []string{left, right} {
		if len(value) > maxSimilarityLength*utf8.UTFMax ||
			utf8.RuneCountInString(value) > maxSimilarityLength {
			return nil, errors.New("duckdb: text similarity length exceeded")
		}
	}

	if !hasLeft || !hasRight {
		return nil, nil //nolint:nilnil // DuckDB принимает nil как SQL NULL.
	}

	a, b := []rune(left), []rune(right)
	switch f.algorithm {
	case "jaccard":
		return jaccard(a, b), nil
	case "jaro_winkler":
		return jaroWinkler(a, b), nil
	default:
		return int64(editDistance(a, b, f.algorithm == damerau)), nil
	}
}

func editDistance(a, b []rune, transpose bool) int {
	// Для полной перестановки нужна строка матрицы перед последним
	// вхождением символа, даже если между ними были вставки и удаления.
	type occurrence struct {
		index  int
		before []int
	}

	last := make(map[rune]occurrence)
	prev := make([]int, len(b)+1)
	curr := make([]int, len(prev))

	for j := range prev {
		prev[j] = j
	}

	for i, x := range a {
		curr[0] = i + 1

		match := -1

		for j, y := range b {
			cost := 1
			if x == y {
				cost = 0
			}

			curr[j+1] = min(prev[j+1]+1, curr[j]+1, prev[j]+cost)
			if transpose && match >= 0 {
				if earlier, ok := last[y]; ok {
					skipped := (i - earlier.index - 1) + (j - match - 1)

					curr[j+1] = min(curr[j+1], earlier.before[match]+skipped+1)
				}
			}

			if x == y {
				match = j
			}
		}

		if transpose {
			reuse := last[x].before

			last[x] = occurrence{i, prev}

			if reuse == nil {
				reuse = make([]int, len(prev))
			}

			prev = reuse
		}

		prev, curr = curr, prev
	}

	return prev[len(b)]
}

func jaccard(a, b []rune) float64 {
	union := make(map[rune]bool)
	for _, x := range a {
		union[x] = true
	}

	common := 0
	for _, y := range b {
		if union[y] {
			common++
		}

		union[y] = false
	}

	if len(union) == 0 {
		return 1
	}

	return float64(common) / float64(len(union))
}

func jaroWinkler(a, b []rune) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}

	radius := max(0, max(len(a), len(b))/2-1)
	used := make([]bool, len(b))
	matched := make([]rune, 0, min(len(a), len(b)))

	for i, x := range a {
		for j := max(0, i-radius); j < min(i+radius+1, len(b)); j++ {
			if !used[j] && x == b[j] {
				used[j] = true

				matched = append(matched, x)

				break
			}
		}
	}

	if len(matched) == 0 {
		return 0
	}

	index, different := 0, 0
	for j, ok := range used {
		if ok {
			if matched[index] != b[j] {
				different++
			}

			index++
		}
	}

	m := float64(len(matched))
	score := (m/float64(len(a)) + m/float64(len(b)) + (m-float64(different)/2)/m) / 3

	if score > 0.7 {
		prefix := 0
		for prefix < min(4, len(a), len(b)) && a[prefix] == b[prefix] {
			prefix++
		}

		score += 0.1 * float64(prefix) * (1 - score)
	}

	return score
}
