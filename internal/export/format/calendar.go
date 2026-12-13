package format

import (
	"fmt"
	"strings"
	"sync"
	"time"

	_ "time/tzdata" // IANA tzdata требуется и в окружении без системной базы.
)

const (
	russianLocale = "[$-419]"
	dateShort     = "dd.mm.yyyy"
	dateLong      = "d mmmm yyyy"
	dateMonth     = "mmmm yyyy"
	dateTime      = "dd.mm.yyyy hh:mm"
	dateClock     = "hh:mm"
	elapsedTime   = "[h]:mm:ss"
)

var moscow = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		panic(err)
	}

	return loc
})

var monthNames = [12][2]string{
	{"Январь", "января"},
	{"Февраль", "февраля"},
	{"Март", "марта"},
	{"Апрель", "апреля"},
	{"Май", "мая"},
	{"Июнь", "июня"},
	{"Июль", "июля"},
	{"Август", "августа"},
	{"Сентябрь", "сентября"},
	{"Октябрь", "октября"},
	{"Ноябрь", "ноября"},
	{"Декабрь", "декабря"},
}

// ReportLocation возвращает часовой пояс отчёта, по умолчанию Europe/Moscow.
func ReportLocation(loc *time.Location) *time.Location {
	if loc == nil {
		return moscow()
	}

	return loc
}

func calendarTime(value any, loc *time.Location) (time.Time, bool) {
	loc = ReportLocation(loc)

	switch date := value.(type) {
	case time.Time:
		return date.In(loc), true
	case string:
		if zoned, err := time.Parse(time.RFC3339, date); err == nil {
			return zoned.In(loc), true
		}

		// Вход без пояса уже содержит местные календарные поля.
		for _, layout := range []string{
			time.DateOnly, time.DateTime, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04",
		} {
			if local, err := time.Parse(layout, date); err == nil {
				return local, true
			}
		}
	}

	return time.Time{}, false
}

func (p excelPattern) calendar(value time.Time) string {
	var rendered string

	switch strings.TrimPrefix(p.mask, russianLocale) {
	case dateShort:
		rendered = value.Format("02.01.2006")
	case dateLong:
		rendered = fmt.Sprintf(
			"%d %s %04d",
			value.Day(),
			monthNames[value.Month()-1][1],
			value.Year(),
		)

	case dateMonth:
		rendered = fmt.Sprintf(
			"%s %04d",
			monthNames[value.Month()-1][0],
			value.Year(),
		)

	case dateTime:
		rendered = value.Format("02.01.2006 15:04")
	case dateClock:
		rendered = value.Format("15:04")
	}

	return p.wrap(rendered, false)
}
