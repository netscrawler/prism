// Package format задаёт отображение значений отчёта в разных форматах вывода.
package format

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Виды форматов ячейки или метрики.
const (
	Number   = "number"
	Integer  = "integer"
	Percent  = "percent"
	Money    = "money"
	Date     = "date"
	DateTime = "datetime"
	Duration = "duration"
	Text     = "text"
)

// Стили календарного формата.
const (
	Short = "short"
	Long  = "long"
	Month = "month"
	Time  = "time"
)

// Допустимые множители помимо единицы и ограничение длины кода.
const (
	ScaleThousands = 0.001
	ScaleMillions  = 0.000001
	ScalePercent   = 100.0

	// MaxCodeLength — предел длины formatCode в Excel (MS-OI29500 §18.8.30).
	MaxCodeLength = 254
)

// Spec задаёт формат значения и параметры его отображения.
type Spec struct {
	Kind      string   `json:"format,omitempty"`
	Decimals  *int     `json:"decimals,omitempty"`
	Prefix    string   `json:"prefix,omitempty"`
	Suffix    string   `json:"suffix,omitempty"`
	Scale     *float64 `json:"scale,omitempty"`
	Currency  string   `json:"currency,omitempty"`
	DateStyle string   `json:"date_style,omitempty"`
	NullText  *string  `json:"null_text,omitempty"`
}

// ExcelNumFmt возвращает числовой код Excel для выбранного формата.
// Для формата по типу колонки передайте spec.WithDefault с её типом.
// Если код не представим в Excel, возвращает пустую строку.
func ExcelNumFmt(spec Spec) string {
	if len(spec.Prefix)+len(spec.Suffix) > MaxCodeLength*utf8.UTFMax {
		return ""
	}

	var code string

	switch spec.Kind {
	case "", Text:
		code = "@"
	case Date, DateTime:
		code = dateCode(spec)
	case Duration:
		code = elapsedTime
	case Number, Integer, Money, Percent:
		code = numberCode(spec)
	default:
		return ""
	}

	if code == "" {
		return ""
	}

	code = literal(spec.Prefix) + code + literal(spec.Suffix)

	var units int

	for _, r := range code {
		units += utf16.RuneLen(r)
	}

	if units > MaxCodeLength {
		return ""
	}

	return code
}

// IsExcelText сообщает, выводит ли код формата значение как текст.
func IsExcelText(code string) bool {
	return parseCode(code).mask == "@"
}

func numberCode(spec Spec) string {
	decimals := 2
	if spec.Kind == Percent || spec.Kind == Integer {
		decimals = 0
	}

	if spec.Decimals != nil {
		decimals = *spec.Decimals
	}

	if decimals < 0 || decimals > MaxCodeLength {
		return ""
	}

	code := "#,##0"
	if decimals != 0 {
		code += "." + strings.Repeat("0", decimals)
	}

	if spec.Scale != nil {
		switch *spec.Scale {
		case 1:
		case ScaleThousands:
			code += ","
		case ScaleMillions:
			code += ",,"
		case ScalePercent:
			if spec.Kind != Percent {
				return ""
			}

		default:
			return ""
		}
	}

	switch spec.Kind {
	case Percent:
		return code + `" "%`
	case Money:
		switch spec.Currency {
		case "", "RUB":
			return code + `" ₽"`
		case "USD":
			return code + `" $"`
		case "EUR":
			return code + `" €"`
		default:
			return ""
		}

	default:
		return code
	}
}

func dateCode(spec Spec) string {
	style := spec.DateStyle
	if style == "" {
		style = Short
		if spec.Kind == DateTime {
			style = DateTime
		}
	}

	switch style {
	case Short:
		return russianLocale + dateShort
	case Long:
		return russianLocale + dateLong
	case Month:
		return russianLocale + dateMonth
	case Time:
		return russianLocale + dateClock
	case DateTime:
		return russianLocale + dateTime
	default:
		return ""
	}
}

func literal(value string) string {
	var result strings.Builder

	for i, part := range strings.Split(value, `"`) {
		if i != 0 {
			result.WriteString(`\"`)
		}

		if part != "" {
			result.WriteByte('"')
			result.WriteString(part)
			result.WriteByte('"')
		}
	}

	return result.String()
}
