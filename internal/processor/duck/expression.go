package duck

import (
	"context"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
	"github.com/shopspring/decimal"
)

// AddColumnRule добавляет одно вычисленное поле, сохраняя исходные.
type AddColumnRule struct {
	Table      string       `json:"table"`
	Column     string       `json:"column"`
	UUID       bool         `json:"-"`
	RunTime    time.Time    `json:"-"`
	TargetType string       `json:"target_type"`
	Rounding   string       `json:"rounding"`
	OnError    string       `json:"on_error"`
	Expression *Expression  `json:"expression"`
	Values     []Expression `json:"values"`
	Left       string       `json:"left"`
	Op         string       `json:"op"`
	Right      string       `json:"right"`
}

// Expression задаёт поле, типизированную константу или бинарную операцию.
type Expression struct {
	Column string      `json:"column"`
	Type   string      `json:"type"`
	Value  string      `json:"value"`
	Op     string      `json:"op"`
	Left   *Expression `json:"left"`
	Right  *Expression `json:"right"`
}

func (rule AddColumnRule) generatedSQL() string {
	if rule.UUID {
		return "uuid()::VARCHAR"
	}

	if !rule.RunTime.IsZero() {
		micros := strconv.FormatInt(rule.RunTime.UnixMicro(), 10)

		return "make_timestamp(" + micros + ")"
	}

	return ""
}

// GeneratedOnly сохраняет число строк Lua, если у входа нет столбцов для регистрации в DuckDB.
func (s *Session) GeneratedOnly(
	ctx context.Context,
	name string,
	rule AddColumnRule,
	rows int,
) (*table.Table, error) {
	column := quoteIdentifier(rule.Column)
	query := "SELECT " + rule.generatedSQL() + " AS " + column +
		" FROM range(" + strconv.Itoa(rows) + ")"

	return s.materialize(ctx, name, query, nil, true)
}

// AddColumn вычисляет выражение над физической таблицей, до чтения DECIMAL в Go.
func (s *Session) AddColumn(
	ctx context.Context,
	name, source string,
	rule AddColumnRule,
) (*table.Table, error) {
	if strings.ContainsRune(rule.Column, 0) || rule.Column == "" {
		return nil, errors.New("duckdb: invalid result column")
	}

	expr, err := s.columnSQL(ctx, source, rule)
	if err != nil {
		return nil, err
	}

	query := "SELECT *, " + expr + " AS " + quoteIdentifier(
		rule.Column,
	) + " FROM memory.main." + quoteIdentifier(
		source,
	)

	return s.materialize(ctx, name, query, nil, true)
}

func (s *Session) columnSQL(
	ctx context.Context,
	source string,
	rule AddColumnRule,
) (string, error) {
	if expr := rule.generatedSQL(); expr != "" {
		return expr, nil
	}

	if rule.Left != "" {
		return s.comparisonSQL(ctx, source, rule)
	}

	var (
		value string
		err   error
	)

	if rule.Expression != nil {
		value, err = s.expressionSQL(rule)
	} else {
		value, err = s.coalesceSQL(rule)
	}

	if err != nil {
		return "", err
	}

	return s.castExpression(
		value,
		CastRule{
			TargetType: rule.TargetType,
			Rounding:   rule.Rounding,
			OnError:    rule.OnError,
		},
	)
}

func (s *Session) coalesceSQL(rule AddColumnRule) (string, error) {
	var args []string

	for i := range rule.Values {
		item := &rule.Values[i]

		arg, err := s.operandSQL(item, rule.OnError)
		if err != nil {
			return "", err
		}

		args = append(args, arg)
		// Константа всегда выбрана, даже если её преобразование вернёт NULL.
		if item.Type != "" {
			break
		}
	}

	return "coalesce(" + strings.Join(args, ",") + ")", nil
}

func (s *Session) operandSQL(e *Expression, onError string) (string, error) {
	if strings.ContainsRune(e.Column, 0) {
		return "", errors.New("duckdb: invalid operand column")
	}

	if e.Column != "" {
		return quoteIdentifier(e.Column) + "::VARCHAR", nil
	}

	literal := "decode(from_hex('" + hex.EncodeToString([]byte(e.Value)) + "'))"
	switch e.Type {
	case decimalTarget, int32Target, int64Target:
		d, ok := parseDecimal(strings.TrimSpace(e.Value))
		if !ok || (e.Type != decimalTarget && !d.IsInteger()) {
			if onError == failOnError {
				return "error('invalid numeric constant')::VARCHAR", nil
			}

			return "NULL::VARCHAR", nil
		}

		if e.Type == decimalTarget {
			return literal, nil
		}
	}

	expr, err := s.castExpression(
		literal,
		CastRule{TargetType: e.Type, OnError: onError},
	)

	return "(" + expr + ")::VARCHAR", err
}

func (s *Session) expressionSQL(rule AddColumnRule) (string, error) {
	if rule.Expression.Op == "" {
		return s.operandSQL(rule.Expression, rule.OnError)
	}

	typ, err := duckdb.NewTypeInfo(duckdb.TYPE_VARCHAR)
	if err != nil {
		return "", err
	}

	f := &expressionFunc{rule: rule, typ: typ}
	if err := f.collect(s, rule.Expression); err != nil {
		return "", err
	}

	s.expressionID++

	name := "prism_expression_" + strconv.Itoa(s.expressionID)

	if err := duckdb.RegisterScalarUDF(s.conn, name, f); err != nil {
		return "", err
	}

	return name + "(" + strings.Join(f.args, ",") + ")", nil
}

type expressionFunc struct {
	rule AddColumnRule
	typ  duckdb.TypeInfo
	args []string
}

func (f *expressionFunc) collect(s *Session, e *Expression) error {
	if e == nil {
		return errors.New("duckdb: missing operand")
	}

	switch e.Op {
	case "":
		arg, err := s.operandSQL(e, f.rule.OnError)

		f.args = append(f.args, arg)

		return err

	case "add", "sub", "mul", "div", "concat":
		if err := f.collect(s, e.Left); err != nil {
			return err
		}

		return f.collect(s, e.Right)

	default:
		return errors.New("duckdb: invalid operation")
	}
}

func (f *expressionFunc) Config() duckdb.ScalarFuncConfig {
	types := make([]duckdb.TypeInfo, len(f.args))
	for i := range types {
		types[i] = f.typ
	}

	return duckdb.ScalarFuncConfig{InputTypeInfos: types, ResultTypeInfo: f.typ}
}

func (f *expressionFunc) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: f.row}
}

func (f *expressionFunc) row(args []driver.Value) (any, error) {
	value, ok := evaluate(f.rule.Expression, &args)
	if !ok {
		if f.rule.OnError == failOnError {
			return nil, errors.New("invalid expression value")
		}

		return nil, nil //nolint:nilnil // DuckDB принимает nil как SQL NULL.
	}

	if value.number == nil {
		return value.text, nil
	}

	switch f.rule.TargetType {
	case int32Target, int64Target, decimalTarget:
		// Сохраняем цифру после шкалы и признак ненулевого остатка для точного округления prism_round.
		n := decimal.NewFromBigInt(value.number.Num(), 0)
		d := decimal.NewFromBigInt(value.number.Denom(), 0)
		q, r := n.QuoRem(d, 5)

		return q.Add(decimal.New(int64(r.Sign()), -6)).String(), nil

	case float32Target, float64Target:
		v, _ := value.number.Float64()

		return strconv.FormatFloat(v, 'g', -1, 64), nil

	default:
		return value.stringValue(), nil
	}
}

type operand struct {
	text   string
	number *big.Rat
}

func (v operand) stringValue() string {
	if v.number == nil {
		return v.text
	}

	places, exact := v.number.FloatPrec()
	if !exact {
		places = 38
	}

	return v.number.FloatString(places)
}

func (v operand) numeric() *big.Rat {
	if v.number != nil {
		return v.number
	}

	n, ok := parseDecimal(strings.TrimSpace(v.text))
	if !ok {
		return nil
	}

	return n.Rat()
}

func evaluate(e *Expression, args *[]driver.Value) (operand, bool) {
	if e.Op == "" {
		text, ok := (*args)[0].(string)

		*args = (*args)[1:]

		return operand{text: text}, ok
	}

	a, ok := evaluate(e.Left, args)
	if !ok {
		return operand{}, false
	}

	b, ok := evaluate(e.Right, args)
	if !ok {
		return operand{}, false
	}

	if e.Op == "concat" {
		return operand{text: a.stringValue() + b.stringValue()}, true
	}

	x, y := a.numeric(), b.numeric()
	if x == nil || y == nil {
		return operand{}, false
	}

	switch e.Op {
	case "add":
		x.Add(x, y)
	case "sub":
		x.Sub(x, y)
	case "mul":
		x.Mul(x, y)
	case "div":
		if y.Sign() == 0 {
			return operand{}, false
		}

		x.Quo(x, y)
	}

	return operand{number: x}, true
}
