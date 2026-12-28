package duck

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"prism/internal/export/table"
)

// FilterRule определяет, какие строки входа попадут в результат.
type FilterRule struct {
	Match      string            `json:"match"`
	Mode       string            `json:"mode"`
	Conditions []FilterCondition `json:"conditions"`
}

// FilterCondition сравнивает поле с литералами его физического типа.
type FilterCondition struct {
	Column string   `json:"column"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

var errFilter = errors.New("duckdb: invalid filter")

// Filter материализует выборку и возвращает исходные строки без повторных преобразований.
func (s *Session) Filter(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule FilterRule,
) (*table.Table, error) {
	join := " AND "
	if rule.Match == "any" {
		join = " OR "
	} else if rule.Match != "" && rule.Match != "all" {
		return nil, errFilter
	}

	if len(rule.Conditions) == 0 {
		return nil, errFilter
	}

	relation := "memory.main." + quoteIdentifier(source)
	parts := make([]string, len(rule.Conditions))

	var args []any

	for i, c := range rule.Conditions {
		part, values, err := s.filterCondition(ctx, relation, input, c)
		if err != nil {
			return nil, err
		}

		parts[i] = "(" + part + ")"

		args = append(args, values...)
	}

	predicate := strings.Join(parts, join)
	if rule.Mode == "reject" {
		predicate = "(" + predicate + ") IS NOT TRUE"
	} else if rule.Mode != "" && rule.Mode != "pass" {
		return nil, errFilter
	}

	indexed, position := indexedRows(relation, input)

	return s.materializeRows(
		ctx,
		name,
		input,
		position,
		"SELECT * FROM "+indexed+" WHERE "+predicate,
		args...)
}

func indexedRows(relation string, input *table.Table) (string, string) {
	// Номер связывает физическую строку с исходной, в том числе при повторах и потере наносекунд при регистрации.
	position := "__prism_position"
	for slices.ContainsFunc(input.Columns, func(c table.Column) bool { return strings.EqualFold(c.Name, position) }) {
		position += "_"
	}

	return "(SELECT *, row_number() OVER () - 1 AS " + position + " FROM " + relation + ")", position
}

func (s *Session) materializeRows(
	ctx context.Context,
	name string,
	input *table.Table,
	position, query string,
	args ...any,
) (*table.Table, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // Возвращаем ошибку запроса или Commit.

	target := "memory.main." + quoteIdentifier(name)

	query = "CREATE TABLE " + target + " AS " + query

	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}

	//nolint:gosec // Имя таблицы экранировано, имя вспомогательного поля задано здесь.
	rows, err := tx.QueryContext(ctx, "SELECT "+position+" FROM "+target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := &table.Table{Columns: input.Columns, Rows: make([][]any, 0)}
	for rows.Next() {
		var index int

		if err := rows.Scan(&index); err != nil {
			return nil, err
		}

		if index < 0 || index >= len(input.Rows) {
			return nil, errFilter
		}

		result.Rows = append(result.Rows, input.Rows[index])
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(
		ctx,
		"ALTER TABLE "+target+" DROP COLUMN "+position,
	); err != nil {
		return nil, err
	}

	return result, tx.Commit()
}

func (s *Session) filterCondition(
	ctx context.Context,
	relation string,
	input *table.Table,
	c FilterCondition,
) (string, []any, error) {
	index := slices.IndexFunc(
		input.Columns,
		func(col table.Column) bool { return col.Name == c.Column },
	)
	if index < 0 || strings.ContainsRune(c.Column, 0) {
		return "", nil, errFilter
	}

	column := quoteIdentifier(c.Column)
	if len(c.Values) == 0 {
		switch c.Op {
		case "is_null":
			return column + " IS NULL", nil, nil
		case "is_not_null":
			return column + " IS NOT NULL", nil, nil
		default:
			return "", nil, errFilter
		}
	}

	typ, err := s.comparableType(ctx, relation, input, index)
	if err != nil {
		return "", nil, err
	}

	casts, args, err := s.typedValues(ctx, typ, c.Values)
	if err != nil {
		return "", nil, err
	}

	expr := filterSQL(column, typ, c.Op, casts)
	if expr == "" {
		return "", nil, errFilter
	}

	return expr, args, nil
}

func (s *Session) typedValues(
	ctx context.Context,
	typ string,
	values []string,
) ([]string, []any, error) {
	group := comparisonGroup(typ)
	args := make([]any, len(values))
	casts := make([]string, len(values))

	for i, value := range values {
		if !fitsTimePrecision(typ, value) {
			return nil, nil, errFilter
		}

		if group == exactNumber {
			d, ok := parseDecimal(strings.TrimSpace(value))
			if !ok {
				return nil, nil, errFilter
			}

			value = d.String()
		}

		args[i] = value
		casts[i] = "CAST(? AS " + typ + ")"
	}

	if typ != typeVarchar {
		if err := s.checkFilterValues(
			ctx,
			casts,
			args,
			group == exactNumber,
		); err != nil {
			return nil, nil, err
		}
	}

	return casts, args, nil
}

var timeFraction = regexp.MustCompile(`\.(\d+)\s*([a-zA-Z]*)`)

// CAST усекает дробь даже при успешном преобразовании. DATE принимаем как YYYY-MM-DD,
// TIMESTAMP — в формате DuckDB с точностью колонки. INTERVAL допускает целые
// единицы DuckDB и дробную часть в HH:MM:SS, секундах и миллисекундах.
func fitsTimePrecision(typ, value string) bool {
	if typ == typeDate {
		_, err := time.Parse(time.DateOnly, strings.TrimSpace(value))

		return err == nil
	}

	interval := typ == inputTypes[table.Duration]
	if !interval && !strings.HasPrefix(typ, "TIMESTAMP") {
		return true
	}

	for _, part := range timeFraction.FindAllStringSubmatch(value, -1) {
		digits := len(strings.TrimRight(part[1], "0"))
		scale := 6

		switch typ {
		case "TIMESTAMP_S":
			scale = 0
		case "TIMESTAMP_MS":
			scale = 3
		case typeTimestampNS:
			scale = 9
		}

		if interval {
			switch strings.ToLower(part[2]) {
			case "", "second", "seconds", "sec", "secs", "s":
				scale = 6
			case "millisecond", "milliseconds", "ms", "msec", "msecs":
				scale = 3
			default:
				scale = 0
			}
		}

		if digits > scale {
			return false
		}
	}

	return true
}

// Проверяем весь список независимо от числа строк и короткого замыкания AND/OR.
func (s *Session) checkFilterValues(
	ctx context.Context,
	casts []string,
	args []any,
	exact bool,
) error {
	//nolint:gosec // Только CAST с типом из comparisonGroup и параметром.
	query := "SELECT unnest([" + strings.Join(casts, ",") + "])::VARCHAR"

	rows, err := s.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return errFilter
	}
	defer rows.Close()

	for i := 0; rows.Next(); i++ {
		var value string

		if err := rows.Scan(&value); err != nil {
			return errFilter
		}

		if exact {
			d, ok := parseDecimal(value)
			if !ok || d.String() != args[i] {
				return errFilter
			}
		}

		switch value {
		case "inf", "-inf", "nan", "infinity", "-infinity":
			return errFilter
		}
	}

	if rows.Err() != nil {
		return errFilter
	}

	return nil
}

func filterSQL(column, typ, op string, values []string) string {
	switch op {
	case "between":
		if len(values) == 2 {
			return column + " BETWEEN " + values[0] + " AND " + values[1]
		}

		return ""

	case "in", "not_in":
		test := " IN "
		if op == "not_in" {
			test = " NOT IN "
		}

		return column + test + "(" + strings.Join(values, ",") + ")"
	}

	if len(values) != 1 || op == "" {
		return ""
	}

	if symbol := comparisons[op]; symbol != "" {
		return column + " " + symbol + " " + values[0]
	}

	if typ != typeVarchar {
		return ""
	}

	switch op {
	case "like":
		return column + " LIKE " + values[0]
	case "not_like":
		return column + " NOT LIKE " + values[0]
	case "starts_with", "ends_with", "contains":
		return op + "(" + column + "," + values[0] + ")"
	}

	return ""
}

func preciseTimes(typ string, input *table.Table, index int) bool {
	if typ == inputTypes[table.Duration] || typ == "TIMESTAMP WITH TIME ZONE" {
		for _, row := range input.Rows {
			switch v := row[index].(type) {
			case time.Duration:
				if v%time.Microsecond != 0 {
					return false
				}

			case time.Time:
				if v.Nanosecond()%1000 != 0 {
					return false
				}
			}
		}
	}

	return true
}
