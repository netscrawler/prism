package html

import (
	"encoding/json/v2"
	"testing"
	"time"

	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestVisualizationIntervals(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)

	start := time.Date(2026, 3, 28, 23, 0, 0, 0, loc)
	end := time.Date(2026, 3, 30, 0, 0, 0, 0, loc)
	middle := start.Add(4 * time.Hour)
	data := table.Table{
		Columns: []table.Column{
			{Name: "from", Type: table.DateTime},
			{Name: "to", Type: table.DateTime},
			{Name: "host", Type: table.String},
			{Name: "status", Type: table.String},
		},
		Rows: [][]any{
			{middle, end, "Б", "Отключён"},
			{start.UTC(), end.UTC(), "Б", "Доступен"},
			{start, middle, "А", "Занят"},
			{nil, end, "А", "Занят"},
			{start, nil, "Б", "Доступен"},
			{start, end, nil, "Занят"},
		},
	}
	opts := VisualizationOptions{X: "from", Y: "to", Value: "host"}

	for _, kind := range []string{"timeline", "gantt", "calendar", "state_history"} {
		opts.Kind = kind
		if kind == "state_history" {
			opts.State = "status"

			data.Rows = append(data.Rows, []any{start, end, "Б", nil})
		}

		view, err := RenderVisualization(t.Context(), data, opts, loc)
		require.NoError(t, err)
		require.Equal(t, loc.String(), view.TimeZone)
		require.Equal(t, kind, view.Kind)
		require.Len(t, view.Intervals, 3)

		first, second, third := view.Intervals[0], view.Intervals[1], view.Intervals[2]
		require.Equal(t, "Б", first.Label)
		require.Equal(t, start.UnixMilli(), first.Start)
		require.Equal(t, end.UnixMilli(), first.End)
		require.Equal(t, "А", second.Label)
		require.Equal(t, middle.UnixMilli(), third.Start)

		if kind == "calendar" {
			require.Equal(t, []string{"2026-03-28", "2026-03-29"}, first.Days)
			require.Equal(t, []string{"2026-03-29"}, third.Days)
		} else {
			require.Nil(t, first.Days)
		}

		if kind == "state_history" {
			require.Equal(t, "Доступен", first.State)
			require.Equal(t, "Отключён", third.State)
		} else {
			require.Empty(t, first.State)
		}
	}
}

func TestVisualizationIntervalLimits(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	data := table.Table{Columns: []table.Column{
		{Name: "a", Type: table.DateTime},
		{Name: "b", Type: table.DateTime},
		{Name: "id", Type: table.Integer},
	}}
	opts := VisualizationOptions{Kind: "calendar", X: "a", Y: "b", Value: "id"}
	render := func() (*Visualization, error) {
		return RenderVisualization(t.Context(), data, opts, time.UTC)
	}

	for _, rows := range [][][]any{nil, {{nil, nil, 0}}} {
		data.Rows = rows

		view, err := render()
		require.NoError(t, err)

		body, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(
			t,
			`{"kind":"calendar","intervals":[],"time_zone":"UTC"}`,
			string(body),
		)
	}

	for _, end := range []time.Time{
		start,
		start.Add(-time.Hour),
		start.Add(time.Nanosecond),
		start.AddDate(10000, 0, 0),
		start.AddDate(0, 0, 5001),
	} {
		data.Rows = [][]any{{start, end, 0}}

		view, err := render()
		require.Error(t, err)
		require.Nil(t, view)
	}

	data.Rows = [][]any{
		{start, start.AddDate(0, 0, 4999), 0},
		{start, start.AddDate(0, 0, 1), 1},
	}

	view, err := render()
	require.NoError(t, err)
	require.Len(t, view.Intervals[0].Days, 4999)

	data.Rows = append(data.Rows, data.Rows[1])
	_, err = render()
	require.Error(t, err)

	opts.Kind = "timeline"
	data.Rows = make([][]any, 5001)

	for i := range data.Rows {
		data.Rows[i] = []any{start, start.Add(time.Hour), i}
	}

	_, err = render()
	require.Error(t, err)

	data.Rows[0][0] = nil
	view, err = render()
	require.NoError(t, err)
	require.Len(t, view.Intervals, 5000)

	opts.X = "id"
	_, err = render()
	require.Error(t, err)

	opts.X = "missing"
	_, err = render()
	require.Error(t, err)
}

func TestCalendarLocalDates(t *testing.T) {
	opts := VisualizationOptions{Kind: "calendar", X: "a", Y: "b", Value: "id"}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	data := table.Table{
		Columns: []table.Column{
			{Name: "a", Type: table.Date},
			{Name: "b", Type: table.Date},
			{Name: "id", Type: table.String},
		},
		Rows: [][]any{{start, start.AddDate(0, 0, 1), "А"}},
	}

	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"2026-03-01"}, view.Intervals[0].Days)
	require.Equal(
		t,
		start.Add(-3*time.Hour).UnixMilli(),
		view.Intervals[0].Start,
	)

	// В 00:01 часы перевели на 23:01 предыдущего дня.
	loc, err := time.LoadLocation("America/St_Johns")
	require.NoError(t, err)

	start = time.Date(2006, 10, 29, 2, 0, 0, 0, time.UTC)
	data.Columns[0].Type, data.Columns[1].Type = table.DateTime, table.DateTime
	data.Rows[0] = []any{start, start.Add(2 * time.Hour), "А"}
	view, err = RenderVisualization(t.Context(), data, opts, loc)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{"2006-10-28", "2006-10-29"},
		view.Intervals[0].Days,
	)
}
