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
	year, month, day := now.Date()
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	start, end := date, date

	switch p {
	case PeriodToday:
		end = date.AddDate(0, 0, 1)
	case PeriodYesterday:
		start = date.AddDate(0, 0, -1)
	case PeriodWeek:
		start = date.AddDate(0, 0, -7)
	case PeriodMonth:
		end = time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
		start = end.AddDate(0, -1, 0)

	default:
		return time.Time{}, time.Time{}, fmt.Errorf(
			"unknown period %q",
			string(p),
		)
	}

	location := now.Location()

	from = localDateStart(start, location)
	to = localDateStart(end, location)

	return from, to, nil
}

// NextDayStart возвращает начало следующего календарного дня в часовом поясе now.
func NextDayStart(now time.Time) time.Time {
	year, month, day := now.Date()
	tomorrow := time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC)

	return localDateStart(tomorrow, now.Location())
}

func localDateStart(date time.Time, location *time.Location) time.Time {
	year, month, day := date.Date()
	guess := time.Date(year, month, day, 0, 0, 0, 0, location)
	zoneStart, zoneEnd := guess.ZoneBounds()
	_, offset := guess.Zone()
	midnight := date.Add(-time.Duration(offset) * time.Second)

	if !zoneStart.IsZero() {
		_, previousOffset := zoneStart.Add(-time.Nanosecond).Zone()
		previousMidnight := date.Add(-time.Duration(previousOffset) * time.Second).
			In(location)
		_, actualOffset := previousMidnight.Zone()

		// При повторе полуночи берём более ранний момент.
		if previousMidnight.Before(midnight) && actualOffset == previousOffset {
			return previousMidnight
		}

		if midnight.Before(zoneStart) {
			return zoneStart
		}
	}

	// При пропуске полуночи границей становится момент перевода часов.
	if zoneEnd.After(guess) && !midnight.Before(zoneEnd) {
		return zoneEnd
	}

	return midnight.In(location)
}
