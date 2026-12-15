package models

import (
	"fmt"
	"time"
)

// PeriodName задаёт календарный интервал данных отчёта.
type PeriodName string

// Периоды задают текущий или предыдущий календарный интервал.
const (
	// PeriodToday — текущий день.
	PeriodToday PeriodName = "today"
	// PeriodYesterday — предыдущий день.
	PeriodYesterday PeriodName = "yesterday"
	// PeriodWeek — последние семь дней.
	PeriodWeek PeriodName = "week"
	// PeriodMonth — предыдущий календарный месяц.
	PeriodMonth PeriodName = "month"
)

// PeriodPresets возвращает готовые интервалы в порядке отображения.
func PeriodPresets() []PeriodName {
	return []PeriodName{PeriodToday, PeriodYesterday, PeriodWeek, PeriodMonth}
}

// periodCodes сопоставляет периодам короткие коды для Telegram callback data.
var periodCodes = map[PeriodName]string{
	PeriodToday:     "t",
	PeriodYesterday: "y",
	PeriodWeek:      "w",
	PeriodMonth:     "m",
}

// ParsePeriod разбирает имя периода: пустая строка означает today.
func ParsePeriod(s string) (PeriodName, error) {
	if s == "" {
		return PeriodToday, nil
	}

	p := PeriodName(s)
	if _, ok := periodCodes[p]; !ok {
		return "", fmt.Errorf("unknown period %q", s)
	}

	return p, nil
}

// Code возвращает короткий код для callback data.
func (p PeriodName) Code() string { return periodCodes[p] }

// PeriodByCode находит период по короткому коду; второй результат сообщает об успехе.
func PeriodByCode(code string) (PeriodName, bool) {
	for p, c := range periodCodes {
		if c == code {
			return p, true
		}
	}

	return "", false
}

// Range возвращает полуинтервал [from, to) в часовом поясе now.
func (p PeriodName) Range(now time.Time) (from, to time.Time, err error) {
	d := time.Date(
		now.Year(),
		now.Month(),
		now.Day(),
		0,
		0,
		0,
		0,
		now.Location(),
	)

	switch p {
	case PeriodToday:
		return d, d.AddDate(0, 0, 1), nil
	case PeriodYesterday:
		return d.AddDate(0, 0, -1), d, nil
	case PeriodWeek:
		return d.AddDate(0, 0, -7), d, nil
	case PeriodMonth:
		first := time.Date(
			now.Year(),
			now.Month(),
			1,
			0,
			0,
			0,
			0,
			now.Location(),
		)

		return first.AddDate(0, -1, 0), first, nil

	default:
		return time.Time{}, time.Time{}, fmt.Errorf(
			"unknown period %q",
			string(p),
		)
	}
}
