package duck

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
	"github.com/shopspring/decimal"
)

// CastRule задаёт замену типа одного поля без изменения его позиции.
type CastRule struct {
	Column     string `json:"column"`
	TargetType string `json:"target_type"`
	Format     string `json:"format"`
	OnError    string `json:"on_error"`
	Rounding   string `json:"rounding"`
}

const (
	int32Target   = "int32"
	int64Target   = "int64"
	float32Target = "float32"
	float64Target = "float64"
	failOnError   = "fail"

	dateTarget       = "date"
	timestampTarget  = "timestamp"
	decimalTarget    = "decimal"
	maxNumericLength = 1024
)

var castTargets = map[string]string{
	"string":        typeVarchar,
	"bool":          typeBoolean,
	int32Target:     typeInteger,
	int64Target:     typeBigInt,
	decimalTarget:   "DECIMAL(18,4)",
	float32Target:   typeFloat,
	float64Target:   typeDouble,
	dateTarget:      typeDate,
	timestampTarget: "TIMESTAMP",
	"json":          "JSON",
}

// Cast оставляет DECIMAL в DuckDB и выдаёт его точным текстом для пробы и отчёта.
func (s *Session) Cast(
	ctx context.Context,
	name, source string,
	rules []CastRule,
) (*table.Table, error) {
	replacements := make([]string, len(rules))
	for i, rule := range rules {
		column := quoteIdentifier(rule.Column)

		expr, err := s.castExpression(column, rule)
		if err != nil {
			return nil, err
		}

		replacements[i] = expr + " AS " + column
	}

	query := "SELECT * REPLACE (" + strings.Join(
		replacements,
		", ",
	) + ") FROM memory.main." + quoteIdentifier(
		source,
	)

	return s.materialize(ctx, name, query, nil, true)
}

func (s *Session) castExpression(column string, rule CastRule) (string, error) {
	if strings.ContainsRune(column, 0) {
		return "", errors.New("duckdb: invalid column")
	}

	target := castTargets[rule.TargetType]
	if target == "" || strings.ContainsRune(rule.Format, 0) {
		return "", errors.New("duckdb: invalid cast rule")
	}

	value := column
	cast, parse := "TRY_CAST", "try_strptime"

	if rule.OnError == failOnError {
		cast, parse = "CAST", "strptime"
	}

	switch rule.TargetType {
	case int32Target, int64Target, decimalTarget:
		if err := s.enableRounding(); err != nil {
			return "", err
		}

		scale := "0"
		if rule.TargetType == decimalTarget {
			scale = "4"
		}

		if _, ok := roundModes[rule.Rounding]; !ok {
			return "", errors.New("duckdb: invalid rounding")
		}

		value = "prism_round(" + column + "::VARCHAR, '" + rule.Rounding + "', '" + scale + "')"

	case dateTarget, timestampTarget:
		if rule.Format != "" {
			format := strings.ReplaceAll(rule.Format, "'", "''")

			value = parse + "(" + column + "::VARCHAR, '" + format + "')"
		}
	}

	expr := cast + "(" + value + " AS " + target + ")"
	// DuckDB принимает бесконечности и даты вне диапазона JSON.
	switch rule.TargetType {
	case float32Target, float64Target, dateTarget, timestampTarget:
		invalid := "NOT isfinite(" + expr + ")"
		if rule.TargetType == dateTarget ||
			rule.TargetType == timestampTarget {
			invalid += " OR year(" + expr + ") NOT BETWEEN 0 AND 9999"
		}

		fallback := "NULL"
		if rule.OnError == failOnError {
			fallback = "error('invalid cast value')"
		}

		expr = "CASE WHEN " + invalid + " THEN " + fallback + " ELSE " + expr + " END"
	}

	return expr, nil
}

func (s *Session) enableRounding() error {
	if s.roundingReady {
		return nil
	}

	typ, err := duckdb.NewTypeInfo(duckdb.TYPE_VARCHAR)
	if err != nil {
		return err
	}

	if err := duckdb.RegisterScalarUDF(
		s.conn,
		"prism_round",
		&roundFunc{typ},
	); err != nil {
		return err
	}

	s.roundingReady = true

	return nil
}

// Приведение к DOUBLE или промежуточному DECIMAL с фиксированной шкалой
// до округления может изменить последнюю цифру и даже вызвать переполнение.
type roundFunc struct{ typ duckdb.TypeInfo }

func (f *roundFunc) Config() duckdb.ScalarFuncConfig {
	return duckdb.ScalarFuncConfig{
		InputTypeInfos: []duckdb.TypeInfo{f.typ, f.typ, f.typ},
		ResultTypeInfo: f.typ,
	}
}

var roundModes = map[string]func(decimal.Decimal, int32) decimal.Decimal{
	"":          decimal.Decimal.Round,
	"half_away": decimal.Decimal.Round,
	"half_even": decimal.Decimal.RoundBank,
	"trunc":     decimal.Decimal.RoundDown,
	"ceil":      decimal.Decimal.RoundCeil,
	"floor":     decimal.Decimal.RoundFloor,
}

func (f *roundFunc) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: roundValue}
}

func roundValue(args []driver.Value) (any, error) {
	raw, rawOK := args[0].(string)
	value := strings.TrimSpace(raw)
	mode, modeOK := args[1].(string)
	round := roundModes[mode]
	// Ограничиваем рост big.Int до вычисления степени. Пустая строка даёт ошибку CAST или NULL в TRY_CAST.
	if !rawOK || !modeOK || round == nil {
		return "", nil
	}

	d, ok := parseDecimal(value)
	if !ok {
		return "", nil
	}

	var scale int32

	if args[2] == "4" {
		scale = 4
	}

	return round(d, scale).String(), nil
}

func parseDecimal(value string) (decimal.Decimal, bool) {
	if len(value) > maxNumericLength {
		return decimal.Zero, false
	}

	// NewFromString удаляет точку до разбора знака и принимает «.-5» за −0,05.
	if strings.HasPrefix(value, ".-") || strings.HasPrefix(value, ".+") {
		return decimal.Zero, false
	}

	d, err := decimal.NewFromString(value)
	if err != nil || d.Exponent() > maxNumericLength ||
		d.Exponent() < -maxNumericLength {
		return decimal.Zero, false
	}

	return d, true
}
