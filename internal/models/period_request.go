package models

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// PeriodRequest содержит либо имя preset, либо обе границы. Nil означает отсутствие поля.
type PeriodRequest struct {
	Preset *string `json:"preset,omitempty"`
	From   *string `json:"from,omitempty"`
	To     *string `json:"to,omitempty"`
}

// ResolvedPeriod хранит границы полуинтервала в UTC и часовой пояс отчёта.
type ResolvedPeriod struct {
	From   time.Time  `json:"from"`
	To     time.Time  `json:"to"`
	TZ     string     `json:"timezone"`
	Preset PeriodName `json:"preset,omitempty"`
}

// time.Parse допускает нестрогую запись и отбрасывает точность меньше наносекунды.
var periodTimestampPattern = regexp.MustCompile(
	`^[0-9]{4}-[0-9]{2}-[0-9]{2}[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9}0*)?` +
		`([Zz]|[+-](0[0-9]|1[0-9]|2[0-3]):[0-5][0-9])$`,
)

// ResolvePeriod вычисляет период относительно base в часовом поясе отчёта.
func ResolvePeriod(
	usesPeriod bool,
	defaultPeriod PeriodName,
	request *PeriodRequest,
	base time.Time,
) (*ResolvedPeriod, error) {
	if !usesPeriod {
		if request != nil {
			return nil, errors.New("report does not use a period")
		}

		return nil, nil //nolint:nilnil // У отчёта без периода снимок периода отсутствует.
	}

	switch {
	case request == nil:
		if defaultPeriod == "" {
			defaultPeriod = PeriodToday
		}

	case request.Preset != nil && request.From == nil && request.To == nil:
		defaultPeriod = PeriodName(*request.Preset)
	case request.Preset == nil && request.From != nil && request.To != nil:
		return resolvePeriodBounds(*request.From, *request.To, base.Location())
	default:
		return nil, errors.New(
			"period requires either preset or both from and to",
		)
	}

	from, to, err := defaultPeriod.Range(base)
	if err != nil {
		return nil, err
	}

	return &ResolvedPeriod{
		From:   from.UTC(),
		To:     to.UTC(),
		TZ:     base.Location().String(),
		Preset: defaultPeriod,
	}, nil
}

func resolvePeriodBounds(
	from, to string,
	location *time.Location,
) (*ResolvedPeriod, error) {
	const maxRequestPeriod = 366 * 24 * time.Hour

	start, err := parsePeriodTimestamp(from)
	if err != nil {
		return nil, fmt.Errorf("from: %w", err)
	}

	end, err := parsePeriodTimestamp(to)
	if err != nil {
		return nil, fmt.Errorf("to: %w", err)
	}

	duration := end.Sub(start)
	if duration <= 0 || duration > maxRequestPeriod {
		return nil, errors.New(
			"period must have positive duration and span at most 366 days",
		)
	}

	return &ResolvedPeriod{From: start, To: end, TZ: location.String()}, nil
}

func parsePeriodTimestamp(value string) (time.Time, error) {
	if !periodTimestampPattern.MatchString(value) {
		return time.Time{}, errors.New("expected RFC3339 timestamp with offset")
	}

	parsed, err := time.Parse(time.RFC3339, strings.ToUpper(value))
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid RFC3339 timestamp: %w", err)
	}

	utc := parsed.UTC()
	if utc.Year() < 0 || utc.Year() > 9999 {
		return time.Time{}, errors.New(
			"RFC3339 timestamp falls outside UTC year range",
		)
	}

	return utc, nil
}
