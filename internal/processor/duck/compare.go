package duck

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"
)

const (
	exactNumber = "exact"
)

var comparisons = map[string]string{
	"":    "=",
	"eq":  "=",
	"neq": "!=",
	"lt":  "<",
	"le":  "<=",
	"gt":  ">",
	"ge":  ">=",
}

func (s *Session) comparisonSQL(
	ctx context.Context,
	source string,
	rule AddColumnRule,
) (string, error) {
	op := comparisons[rule.Op]
	if op == "" || strings.ContainsRune(rule.Left, 0) ||
		strings.ContainsRune(rule.Right, 0) {
		return "", errors.New("duckdb: invalid comparison")
	}

	left, right := quoteIdentifier(rule.Left), quoteIdentifier(rule.Right)

	a, b, err := s.comparisonTypes(ctx, source, left, right)
	if err != nil {
		return "", err
	}

	group := comparisonGroup(a)
	if group == "" || group != comparisonGroup(b) {
		return "", errors.New("duckdb: incompatible comparison types")
	}

	if group == exactNumber && a != b {
		left, right = scaledInteger(left), scaledInteger(right)
	}

	return left + " " + op + " " + right, nil
}

func (s *Session) comparisonTypes(
	ctx context.Context,
	source, left, right string,
) (string, string, error) {
	// Физические типы нужны даже на пустом входе. В Go DECIMAL может быть строкой.
	query := "SELECT typeof(first(" + left + ")), typeof(first(" + right + ")) FROM memory.main." + quoteIdentifier(
		source,
	) + " WHERE false"

	var a, b string

	if err := s.conn.QueryRowContext(ctx, query).Scan(&a, &b); err != nil {
		return "", "", err
	}

	return a, b, nil
}

func comparisonGroup(typ string) string {
	kind, _, err := outputType(typ, "")
	switch {
	case err != nil, kind == table.String && typ != typeVarchar:
		return ""
	case typ == typeFloat || typ == typeDouble:
		return "approximate"
	case kind == table.Number || kind == table.Integer:
		return exactNumber
	default:
		return typ
	}
}

// Общий DECIMAL может потребовать больше 38 цифр. BIGNUM вмещает обе части со шкалой 38.
func scaledInteger(column string) string {
	return "(split_part(" + column + "::VARCHAR, '.', 1) || rpad(split_part(" + column + "::VARCHAR, '.', 2), 38, '0'))::BIGNUM"
}

func (s *Session) comparableType(
	ctx context.Context,
	relation string,
	input *table.Table,
	index int,
) (string, error) {
	column := quoteIdentifier(input.Columns[index].Name)

	var typ string

	if err := s.conn.QueryRowContext(ctx, "SELECT typeof(first("+column+")) FROM "+relation+" WHERE false").
		Scan(&typ); err != nil {
		return "", err
	}

	if comparisonGroup(typ) == "" || !preciseTimes(typ, input, index) {
		return "", errors.New("duckdb: unsupported comparison field")
	}

	return typ, nil
}
