package duck

import (
	"errors"
	"fmt"
	"strings"

	"prism/internal/component"
)

var (
	// ErrPrecisionLoss означает, что общий тип операндов требует больше 38 цифр.
	ErrPrecisionLoss = errors.New("duckdb: insufficient decimal precision")
	// ErrZeroDivisor означает, что округление превратило делитель в ноль.
	ErrZeroDivisor = errors.New("duckdb: divisor rounds to zero")
)

func (rule StringRule) modExpression(
	field, typ string,
) (string, string, error) {
	if !component.ValidDivisor(rule.Divisor) ||
		(rule.OnPrecisionLoss != "" && rule.OnPrecisionLoss != "stop" && rule.OnPrecisionLoss != "round") {
		return "", "", errors.New("duckdb: invalid modulo rule")
	}

	d, ok := parseDecimal(rule.Divisor)
	if !ok {
		return "", "", errors.New("duckdb: invalid divisor")
	}

	// Знак делителя не влияет на остаток, а MIN_INT % -1 вызывает переполнение.
	d = d.Abs()

	divisor := d.String()

	if typ == typeFloat || typ == typeDouble {
		return "CASE WHEN isfinite(" + field + ") THEN " + field + "::DOUBLE % ?::DOUBLE END", divisor, nil
	}

	whole, scale, err := modDigits(typ)
	if err != nil {
		return "", "", err
	}

	integer, fraction, _ := strings.Cut(divisor, ".")

	scale = max(scale, len(fraction))

	available := 38 - max(whole, len(strings.TrimLeft(integer, "0")))

	if scale > available {
		if rule.OnPrecisionLoss != "round" || available < 0 || available > 38 {
			return "", "", ErrPrecisionLoss
		}

		scale = available
		d = d.Round(int32(available))

		if d.IsZero() {
			return "", "", ErrZeroDivisor
		}

		divisor = d.String()
	}

	// Часть 128-битных целых шире DECIMAL, но остаток всегда меньше делителя.
	if typ == typeHugeInt || typ == typeUHugeInt {
		return "(" + field + " % ?::" + typ + ")::DECIMAL(38,0)", divisor, nil
	}

	cast := fmt.Sprintf("::DECIMAL(38,%d)", scale)

	return field + cast + " % ?" + cast, divisor, nil
}

func modDigits(typ string) (int, int, error) {
	switch typ {
	case "TINYINT", "UTINYINT":
		return 3, 0, nil
	case "SMALLINT", "USMALLINT":
		return 5, 0, nil
	case typeInteger, "UINTEGER":
		return 10, 0, nil
	case typeBigInt:
		return 19, 0, nil
	case typeUBigInt:
		return 20, 0, nil
	case typeHugeInt, typeUHugeInt:
		return 38, 0, nil
	}

	var width, scale int

	_, err := fmt.Sscanf(typ, "DECIMAL(%d,%d)", &width, &scale)
	if err != nil || !strings.HasSuffix(typ, ")") {
		return 0, 0, errors.New("duckdb: numeric column required")
	}

	return width - scale, scale, nil
}
