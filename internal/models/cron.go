// Package models содержит доменные модели отчётов, пользователей и событий.
package models

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// SheduleUnit связывает имя расписания и тип события с cron-выражением.
type SheduleUnit struct {
	// Crontab — cron-выражение для запуска задачи.
	Crontab string `db:"cron"`
	// Name — системное имя расписания.
	Name string `db:"name"`

	// EventType — тип запускаемого события.
	EventType int `db:"event_type"`
}

// String возвращает имя расписания вместе с cron-выражением.
func (s SheduleUnit) String() string {
	return fmt.Sprintf("%s: %s", s.Name, s.Crontab)
}

// CronVO содержит проверенное пятичастное cron-выражение без секунд.
type CronVO string

// ErrInvalidCron означает, что cron-выражение не прошло проверку.
var ErrInvalidCron = errors.New("invalid cron")

// ErrImpossibleCronDate указывает на отсутствие допустимого дня в выбранных месяцах.
var ErrImpossibleCronDate = errors.New("impossible cron date")

var cronParser = cron.NewParser(
	cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow,
)

// ParseCron разбирает пять полей cron без встроенного часового пояса.
func ParseCron(expression string) (cron.Schedule, error) {
	expression = strings.TrimSpace(expression)
	if strings.HasPrefix(expression, "TZ=") ||
		strings.HasPrefix(expression, "CRON_TZ=") {
		return nil, ErrInvalidCron
	}

	schedule, err := cronParser.Parse(expression)
	if err != nil {
		return nil, ErrInvalidCron
	}

	// В високосном году UTC есть все даты и дни недели каждого месяца.
	// При двух ограниченных полях дня движок использует ИЛИ.
	leapYear := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	if schedule.Next(leapYear.Add(-time.Second)).IsZero() {
		return nil, ErrImpossibleCronDate
	}

	return localCron{schedule: schedule}, nil
}

type localCron struct {
	schedule cron.Schedule
}

func (c localCron) Next(after time.Time) time.Time {
	// Диапазон между соседними 29 февраля может достигать восьми лет.
	const searchYears = 8

	loc := after.Location()
	limit := after.AddDate(searchYears, 0, 0).Add(time.Nanosecond)
	cursor, start := after, after

	for cursor.Before(limit) {
		_, offset := cursor.Zone()
		_, end := cursor.ZoneBounds()

		if !end.IsZero() && !end.After(cursor) {
			// POSIX-правило в Go может считать конец високосного года как 365 суток.
			end = time.Date(cursor.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC).
				In(loc)
		}

		if end.IsZero() || limit.Before(end) {
			end = limit
		}

		// В пределах постоянного смещения поиск не пропускает даты при переводе часов.
		next := c.nextInZone(start.In(time.FixedZone("", offset)), end)
		if !next.IsZero() && next.Before(end) {
			return next.In(loc)
		}

		cursor = end
		start = end.Add(-time.Nanosecond)
	}

	return time.Time{}
}

func (c localCron) nextInZone(start, end time.Time) time.Time {
	next := c.schedule.Next(start)
	if !next.IsZero() {
		return next
	}

	// robfig/cron прекращает поиск после пятого года от начального.
	const nextSearchYear = 6

	retry := time.Date(
		start.Year()+nextSearchYear,
		time.January,
		1,
		0,
		0,
		0,
		0,
		start.Location(),
	)
	if !retry.Before(end) {
		return time.Time{}
	}

	return c.schedule.Next(retry.Add(-time.Nanosecond))
}

// NewCron проверяет стандартное cron-выражение из пяти полей.
func NewCron(cronExpr string) (CronVO, error) {
	if _, err := ParseCron(cronExpr); err != nil {
		return "", err
	}

	return CronVO(cronExpr), nil
}
