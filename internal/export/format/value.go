package format

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"support_bot/internal/export/table"

	"github.com/shopspring/decimal"
)

// WithDefault выбирает формат по типу колонки, если он ещё не задан.
func (s Spec) WithDefault(kind table.Type) Spec {
	if s.Kind != "" {
		return s
	}

	switch kind {
	case table.Integer,
		table.Number,
		table.Date,
		table.DateTime,
		table.Duration:
		s.Kind = string(kind)
	default:
		s.Kind = Text
	}

	return s
}

// FormatValue отображает значение по коду Excel в русской локали.
// Если тип колонки известен, передайте spec.WithDefault с её типом.
// При loc == nil применяется Europe/Moscow.
//
//nolint:revive // Имя задано контрактом EXP-FMT-03.
func FormatValue(value any, spec Spec, loc *time.Location) string {
	if value == nil {
		if spec.NullText != nil {
			return *spec.NullText
		}

		return ""
	}

	kind := valueType(value)
	code := ExcelNumFmt(spec.WithDefault(kind))

	if code == "" {
		return fmt.Sprint(value)
	}

	pattern := parseCode(code)

	switch {
	case pattern.mask == "@":
		return pattern.wrap(fmt.Sprint(value), false)
	case pattern.mask == elapsedTime:
		if duration, ok := value.(time.Duration); ok {
			return pattern.duration(duration)
		}

	case strings.HasPrefix(pattern.mask, russianLocale):
		if date, ok := calendarTime(value, loc); ok {
			return pattern.calendar(date)
		}

	case kind == table.Integer || kind == table.Number:
		if number, err := decimal.NewFromString(fmt.Sprint(value)); err == nil {
			return pattern.number(number)
		}
	}

	return fmt.Sprint(value)
}

func valueType(value any) table.Type {
	switch value.(type) {
	case time.Time:
		return table.DateTime
	case time.Duration:
		return table.Duration
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return table.Integer
	case float32, float64:
		return table.Number
	default:
		return table.String
	}
}

type excelPattern struct {
	prefix  string
	mask    string
	suffix  string
	percent bool
}

func parseCode(code string) excelPattern {
	var prefix, mask, suffix strings.Builder

	literal := &prefix
	percent := false

	for code != "" {
		switch code[0] {
		case '"':
			part, rest, _ := strings.Cut(code[1:], `"`)
			literal.WriteString(part)

			code = rest

		case '\\':
			_, width := utf8.DecodeRuneInString(code[1:])
			literal.WriteString(code[1 : 1+width])

			code = code[1+width:]

		case '%':
			percent = true

			suffix.WriteByte('%')

			code = code[1:]

		default:
			mask.WriteByte(code[0])

			literal = &suffix
			code = code[1:]
		}
	}

	return excelPattern{
		prefix:  prefix.String(),
		mask:    mask.String(),
		suffix:  suffix.String(),
		percent: percent,
	}
}

func (p excelPattern) wrap(value string, negative bool) string {
	sign := ""
	if negative {
		sign = "-"
	}

	return sign + p.prefix + value + p.suffix
}

//nolint:gosec // Длина кода Excel ограничена, коэффициенты чисел помещаются в uint64 или float64.
func (p excelPattern) number(value decimal.Decimal) string {
	const precision = 15

	if extraDigits := value.NumDigits() - precision; extraDigits > 0 {
		value = value.RoundDown(-value.Exponent() - int32(extraDigits))
	}

	mask := strings.TrimRight(p.mask, ",")
	shift := -3 * (len(p.mask) - len(mask))

	if p.percent {
		shift += 2
	}

	integerMask, fractionalMask, _ := strings.Cut(mask, ".")
	magnitude := value.Abs().Shift(int32(shift))
	rendered := magnitude.StringFixed(int32(len(fractionalMask)))
	integer, fraction, hasFraction := strings.Cut(rendered, ".")

	if strings.ContainsRune(integerMask, ',') {
		integer = groupThousands(integer)
	}

	if hasFraction {
		integer += "," + fraction
	}

	return p.wrap(integer, value.IsNegative())
}

func groupThousands(integer string) string {
	var grouped strings.Builder

	for i := range len(integer) {
		if i != 0 && (len(integer)-i)%3 == 0 {
			grouped.WriteRune('\u00a0')
		}

		grouped.WriteByte(integer[i])
	}

	return grouped.String()
}

func (p excelPattern) duration(value time.Duration) string {
	seconds := int64(value / time.Second)
	fraction := value % time.Second

	if fraction >= time.Second/2 {
		seconds++
	} else if fraction <= -time.Second/2 {
		seconds--
	}

	negative := seconds < 0
	if negative {
		seconds = -seconds
	}

	rendered := fmt.Sprintf(
		"%d:%02d:%02d",
		seconds/3600,
		seconds/60%60,
		seconds%60,
	)

	return p.wrap(rendered, negative)
}
