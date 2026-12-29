package duck

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"prism/internal/component"
	"prism/internal/export/table"
)

// DateDiffRule задаёт разность двух дат одной строки.
type DateDiffRule struct {
	Table        string `json:"table"`
	StartColumn  string `json:"start_column"`
	EndColumn    string `json:"end_column"`
	Unit         string `json:"unit"`
	OutputColumn string `json:"output_column"`
}

// AddedColumn возвращает имя нового поля разности.
func (rule DateDiffRule) AddedColumn() string {
	return cmp.Or(rule.OutputColumn, "date_diff")
}

// DateDiff считает разность от начала к концу по правилам DuckDB date_diff.
func (s *Session) DateDiff(
	ctx context.Context,
	name, source string,
	rule DateDiffRule,
) (*table.Table, error) {
	start := quoteIdentifier(rule.StartColumn)
	end := quoteIdentifier(rule.EndColumn)

	startType, endType, err := s.comparisonTypes(ctx, source, start, end)
	if err != nil {
		return nil, err
	}

	start = dateTimeOperand(start, startType)
	end = dateTimeOperand(end, endType)

	unit := dateTimeUnit(rule.Unit)

	if start == "" || end == "" || unit == "" {
		return nil, errors.New("duckdb: invalid date difference")
	}

	expr := "date_diff(" + quoteLiteral(unit) + ", " + start + ", " + end + ")"
	output := quoteIdentifier(rule.AddedColumn())
	from := "memory.main." + quoteIdentifier(source)
	query := "SELECT *, " + expr + " AS " + output + " FROM " + from

	return s.materialize(ctx, name, query, nil, false)
}

func dateTimeUnit(unit string) string {
	units := component.DateTimeUnits()

	unit = cmp.Or(unit, units[0])
	if !slices.Contains(units, unit) {
		return ""
	}

	return unit
}

func dateTimeOperand(field, typ string) string {
	kind, _, err := outputType(typ, field)
	if err != nil || (kind != table.Date && kind != table.DateTime) {
		return ""
	}

	if typ == typeTimestampTZ {
		// Преобразование через эпоху не зависит от часового пояса сессии.
		return "make_timestamp(epoch_us(" + field + "))"
	}

	return field
}
