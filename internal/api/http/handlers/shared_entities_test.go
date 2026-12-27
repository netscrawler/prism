package handlers

import (
	"testing"
	"time"

	"prism/internal/models"
	"prism/internal/shareddelivery"

	"github.com/stretchr/testify/require"
)

func TestCronPreviewMatchesScheduledTicks(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	h := SharedEntitiesHandler{location: loc}
	for _, tc := range []struct {
		expression string
		before     time.Time
		first      time.Time
	}{
		{"30 2 * * *", time.Date(2026, 3, 8, 0, 0, 0, 0, loc), time.Date(2026, 3, 9, 6, 30, 0, 0, time.UTC)},
		{"30 1 * * *", time.Date(2026, 11, 1, 0, 0, 0, 0, loc), time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)},
	} {
		schedule, err := models.ParseCron(tc.expression)
		require.NoError(t, err)

		runs, err := h.nextRuns(tc.expression, tc.before)
		require.NoError(t, err)
		require.Len(t, runs, 5)
		require.Equal(t, tc.first, runs[0])

		if tc.before.Month() == time.November {
			require.Equal(t, tc.first.Add(time.Hour), runs[1])
		}

		entity := h.responseEntity(
			shareddelivery.Entity{Cron: &tc.expression},
			tc.before,
		)
		require.Equal(t, runs, entity.NextRuns)

		tick := tc.before
		for _, run := range runs {
			tick = schedule.Next(tick)
			require.Equal(t, tick.UTC(), run)
		}
	}
}
