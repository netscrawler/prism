package document

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/table"
	"prism/internal/models"
)

// Interval хранит полуоткрытый период в миллисекундах Unix.
type Interval struct {
	Label string   `json:"label"`
	Start int64    `json:"start"`
	End   int64    `json:"end"`
	State string   `json:"state,omitempty"`
	Days  []string `json:"days,omitempty"`
}

// IntervalFields задаёт привязки временной панели.
type IntervalFields struct {
	Kind, X, Y, Value, State string
}

// ResolveIntervals сохраняет все полные интервалы в порядке начала.
func ResolveIntervals(
	ctx context.Context,
	source table.Table,
	opts IntervalFields,
	loc *time.Location,
) ([]Interval, error) {
	index, err := indexTable(ctx, source)
	if err != nil {
		return nil, err
	}

	input := chartInput{source: source, index: index}
	x, y := categoryField(opts.X, "/x"), categoryField(opts.Y, "/y")
	label := categoryField(opts.Value, "/value")

	var state *chartField

	if opts.Kind == "state_history" {
		state = categoryField(opts.State, "/state")
	}

	if err := input.bind(x, y, label, state); err != nil {
		return nil, err
	}

	for _, field := range []*chartField{x, y} {
		if input.axisType(field) != axisTime {
			return nil, withBlockPath(
				blockFailure("Для границ периода нужны даты или время."),
				field.path,
			)
		}
	}

	loc = format.ReportLocation(loc)

	boundary := func(field *chartField, row []any) (time.Time, bool) {
		at, ok := field.value(row).(time.Time)
		if ok && source.Columns[field.index].Type == table.Date {
			return models.LocalDateStart(at, loc), true
		}

		return at.In(loc), ok
	}

	intervals := make([]Interval, 0)
	remaining := maxChartPoints

	for _, row := range source.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		start, okStart := boundary(x, row)
		end, okEnd := boundary(y, row)

		if !okStart || !okEnd || label.value(row) == nil ||
			state != nil && state.value(row) == nil {
			continue
		}

		item := Interval{
			Label: categoryLabel(label.value(row)),
			Start: start.UnixMilli(),
			End:   end.UnixMilli(),
		}
		if state != nil {
			item.State = categoryLabel(state.value(row))
		}

		if strings.TrimSpace(item.Label) == "" ||
			state != nil && strings.TrimSpace(item.State) == "" {
			continue
		}

		if len(intervals) == maxChartPoints {
			return nil, chartLimit()
		}

		if start.Year() < 1 || start.Year() > 9999 || end.Year() < 1 ||
			end.Year() > 9999 ||
			item.Start >= item.End {
			return nil, blockFailure("Некорректные границы периода.")
		}

		if opts.Kind == "calendar" {
			days, err := calendarDays(start, item.End, remaining)
			if err != nil {
				return nil, err
			}

			item.Days = days

			remaining -= len(days)
		}

		intervals = append(intervals, item)
	}

	slices.SortStableFunc(
		intervals,
		func(a, b Interval) int { return cmp.Compare(a.Start, b.Start) },
	)

	return intervals, nil
}

func calendarDays(at time.Time, end int64, remaining int) ([]string, error) {
	var days []string

	seen := make(map[string]bool)

	for at.UnixMilli() < end {
		day := at.Format(time.DateOnly)
		if !seen[day] {
			if len(days) == remaining {
				return nil, chartLimit()
			}

			seen[day] = true
			days = append(days, day)
		}

		// До следующей местной полуночи может смениться смещение.
		_, offset := at.Zone()
		y, m, d := at.Date()
		next := time.Date(y, m, d+1, 0, 0, -offset, 0, time.UTC)

		if _, change := at.ZoneBounds(); change.After(at) &&
			change.Before(next) {
			next = change
		}

		at = next.In(at.Location())
	}

	return days, nil
}
