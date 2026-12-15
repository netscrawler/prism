package models_test

import (
	"testing"
	"time"

	"support_bot/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPeriodName_Range проверяет границы календарных интервалов.
func TestPeriodName_Range(t *testing.T) {
	t.Parallel()

	loc := time.UTC
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, loc)
	}

	mar := time.Date(2026, 3, 10, 15, 4, 5, 0, loc)
	jan := time.Date(2026, 1, 15, 12, 0, 0, 0, loc)
	leap := time.Date(2028, 3, 1, 12, 0, 0, 0, loc)

	tests := []struct {
		// name — проверяемый сценарий.
		name string
		// p — вычисляемый период.
		p models.PeriodName
		// now — время, относительно которого вычисляется период.
		now time.Time
		// from и to — ожидаемые начало и конец полуинтервала.
		from, to time.Time
	}{
		{"today", models.PeriodToday, mar, at(2026, 3, 10), at(2026, 3, 11)},
		{
			"yesterday",
			models.PeriodYesterday,
			mar,
			at(2026, 3, 9),
			at(2026, 3, 10),
		},
		{"week", models.PeriodWeek, mar, at(2026, 3, 3), at(2026, 3, 10)},
		{"month", models.PeriodMonth, mar, at(2026, 2, 1), at(2026, 3, 1)},
		{
			"month january",
			models.PeriodMonth,
			jan,
			at(2025, 12, 1),
			at(2026, 1, 1),
		},
		{"week leap", models.PeriodWeek, leap, at(2028, 2, 23), at(2028, 3, 1)},
		{
			"yesterday leap",
			models.PeriodYesterday,
			leap,
			at(2028, 2, 29),
			at(2028, 3, 1),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			from, to, err := tt.p.Range(tt.now)
			require.NoError(t, err)
			assert.True(t, tt.from.Equal(from), "from: %s", from)
			assert.True(t, tt.to.Equal(to), "to: %s", to)
		})
	}

	_, _, err := models.PeriodName("bogus").Range(time.Now())
	require.Error(t, err)
}

func TestPeriodName_RangeMidnightTransitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		zone     string
		date     string
		from, to string
	}{
		{
			zone: "America/Santiago",
			date: "2024-09-08",
			from: "2024-09-08T04:00:00Z",
			to:   "2024-09-09T03:00:00Z",
		},
		{
			zone: "Asia/Amman",
			date: "2021-10-29",
			from: "2021-10-28T21:00:00Z",
			to:   "2021-10-29T22:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.zone, func(t *testing.T) {
			t.Parallel()

			location, err := time.LoadLocation(tt.zone)
			require.NoError(t, err)

			noon, err := time.ParseInLocation(
				time.DateTime,
				tt.date+" 12:00:00",
				location,
			)
			require.NoError(t, err)

			from, to, err := models.PeriodToday.Range(noon)
			require.NoError(t, err)
			require.Equal(t, location, from.Location())
			require.Equal(t, location, to.Location())
			require.Equal(t, tt.from, from.UTC().Format(time.RFC3339))
			require.Equal(t, tt.to, to.UTC().Format(time.RFC3339))
		})
	}
}

// TestParsePeriod проверяет разбор имён периодов и значения по умолчанию.
func TestParsePeriod(t *testing.T) {
	t.Parallel()

	p, err := models.ParsePeriod("")
	require.NoError(t, err)
	assert.Equal(t, models.PeriodToday, p)

	p, err = models.ParsePeriod("week")
	require.NoError(t, err)
	assert.Equal(t, models.PeriodWeek, p)

	_, err = models.ParsePeriod("bogus")
	require.Error(t, err)
}

// TestPeriodCodes проверяет прямое и обратное преобразование коротких кодов.
func TestPeriodCodes(t *testing.T) {
	t.Parallel()

	all := []models.PeriodName{
		models.PeriodToday,
		models.PeriodYesterday,
		models.PeriodWeek,
		models.PeriodMonth,
	}

	for _, p := range all {
		got, ok := models.PeriodByCode(p.Code())
		assert.True(t, ok)
		assert.Equal(t, p, got)
	}

	_, ok := models.PeriodByCode("x")
	assert.False(t, ok)
}
