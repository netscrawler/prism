package duck

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"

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

	unit := dateTimeUnit(rule.Unit, component.DateTimeUnits())

	if start == "" || end == "" || unit == "" {
		return nil, errors.New("duckdb: invalid date difference")
	}

	expr := "date_diff(" + quoteLiteral(unit) + ", " + start + ", " + end + ")"
	output := quoteIdentifier(rule.AddedColumn())
	from := "memory.main." + quoteIdentifier(source)
	query := "SELECT *, " + expr + " AS " + output + " FROM " + from

	return s.materialize(ctx, name, query, nil, false)
}

func (rule StringRule) dateAdd(field, typ string) string {
	unit := dateTimeUnit(rule.Unit, component.DateIntervalUnits())
	if unit == "" {
		return ""
	}

	amount := 1
	if rule.Amount != nil {
		if !validRowNumber(math.Abs(*rule.Amount)) {
			return ""
		}

		amount = int(*rule.Amount)
	}

	expr := field + " + (" + strconv.Itoa(
		amount,
	) + " * INTERVAL 1 " + unit + ")"

	return checkedDateTime(expr, typ)
}

func (rule StringRule) dateBin(field string) string {
	unit := dateTimeUnit(rule.Unit, component.DateBinUnits())
	if unit == "" {
		return ""
	}

	count := 5
	if rule.Count != nil {
		n := *rule.Count
		if !validRowNumber(n) || n < 1 || n > component.MaxDateBinCount {
			return ""
		}

		count = int(n)
	}

	width := quoteLiteral(strconv.Itoa(count) + " " + unit)
	expr := "time_bucket(INTERVAL " + width + ", " + field + ", TIMESTAMP '1970-01-01')"

	return checkedDateTime(expr, "TIMESTAMP")
}

func fromEpoch(field, typ string) string {
	kind, _, err := outputType(typ, field)
	if err != nil || (kind != table.Integer && kind != table.Number) {
		return ""
	}

	// Округляем десятичные секунды без DOUBLE, расширяем произведение до 128 бит.
	micros := "(" + field + "::DECIMAL(18,6) * 1000000::HUGEINT)::BIGINT"
	if typ == typeFloat || typ == typeDouble {
		// Масштабирование всего числа в DOUBLE теряет микросекунды на больших датах.
		micros = "trunc(" + field + ")::BIGINT * 1000000 + round((" + field + "::DOUBLE % 1) * 1000000)::BIGINT"
	}

	return checkedDateTime("make_timestamp("+micros+")", "TIMESTAMP")
}

func checkedDateTime(expr, typ string) string {
	// JSON-проба поддерживает только четырёхзначный год.
	expr = "CASE WHEN year(" + expr + ") NOT BETWEEN 0 AND 9999 " +
		"THEN error('date out of range') ELSE " + expr + " END"
	if typ == typeTimestampTZ {
		return "make_timestamptz(epoch_us(" + expr + "))"
	}

	return expr
}

func (rule StringRule) dateTimeZone(field, typ string) string {
	if !component.ValidTimeZone(rule.Timezone) ||
		dateTimeOperand(field, typ) == "" {
		return ""
	}

	zone := " AT TIME ZONE " + quoteLiteral(rule.Timezone)
	if typ == typeTimestampTZ {
		return checkedDateTime("("+field+")"+zone, "TIMESTAMP")
	}

	// Для DATE DuckDB неявно выбирает TIMESTAMPTZ_NS с узким диапазоном.
	instant := "(" + field + ")::TIMESTAMP" + zone

	return checkedDateTime(
		dateTimeOperand(instant, typeTimestampTZ),
		typeTimestampTZ,
	)
}

func (rule StringRule) finiteDateTime(field, typ string) string {
	value := field
	if typ == typeTimestampNS && rule.Operation != dateEpoch {
		// Приведение к TIMESTAMP округляет до ближайшей микросекунды, нужна нижняя граница.
		ns := "epoch_ns(" + field + ")"

		value = "make_timestamp(" + ns + " // 1000 - (" + ns + " % 1000 < 0)::BIGINT)"
	}

	// После перехода к UTC бесконечность неотличима от NULL.
	return "CASE WHEN isinf(" + field + ") THEN error('date out of range') ELSE " + value + " END"
}

func dateTimeUnit(unit string, units []string) string {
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
