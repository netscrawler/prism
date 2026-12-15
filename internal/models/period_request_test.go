package models_test

import (
	"testing"
	"time"

	"support_bot/internal/models"

	"github.com/stretchr/testify/require"
)

func TestResolvePeriodCalendar(t *testing.T) {
	t.Parallel()

	location, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	tests := []struct {
		name          string
		base          time.Time
		defaultPeriod models.PeriodName
		request       *models.PeriodRequest
		wantPreset    models.PeriodName
		from, to      string
	}{
		{
			name:          "default month in January",
			base:          time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC),
			defaultPeriod: models.PeriodMonth,
			wantPreset:    models.PeriodMonth,
			from:          "2025-12-01T05:00:00Z",
			to:            "2026-01-01T05:00:00Z",
		},
		{
			name:          "requested yesterday after spring transition",
			base:          time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC),
			defaultPeriod: models.PeriodMonth,
			request:       &models.PeriodRequest{Preset: new("yesterday")},
			wantPreset:    models.PeriodYesterday,
			from:          "2026-03-08T05:00:00Z",
			to:            "2026-03-09T04:00:00Z",
		},
		{
			name:       "today without a default across UTC date boundary",
			base:       time.Date(2026, 4, 1, 2, 0, 0, 0, time.UTC),
			wantPreset: models.PeriodToday,
			from:       "2026-03-31T04:00:00Z",
			to:         "2026-04-01T04:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			period, err := models.ResolvePeriod(
				true,
				tt.defaultPeriod,
				tt.request,
				tt.base.In(location),
			)
			require.NoError(t, err)
			require.Equal(t, tt.wantPreset, period.Preset)
			require.Equal(t, location.String(), period.TZ)
			require.Equal(t, tt.from, period.From.Format(time.RFC3339))
			require.Equal(t, tt.to, period.To.Format(time.RFC3339))
		})
	}
}

func TestResolvePeriodCustomBounds(t *testing.T) {
	t.Parallel()

	period, err := models.ResolvePeriod(true, "", &models.PeriodRequest{
		From: new("2024-01-01T03:00:00+03:00"),
		To:   new("2024-12-31t23:00:00.0000000000-01:00"),
	}, time.Now().UTC())
	require.NoError(t, err)
	require.Empty(t, period.Preset)
	require.Equal(t, "UTC", period.TZ)
	require.Equal(t, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), period.From)
	require.Equal(t, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), period.To)
}

func TestResolvePeriodInvalid(t *testing.T) {
	t.Parallel()

	const (
		validFrom = "2024-01-01T00:00:00Z"
		validTo   = "2025-01-01T00:00:00Z"
	)

	tests := []struct {
		name    string
		request models.PeriodRequest
	}{
		{"empty", models.PeriodRequest{}},
		{"missing bound", models.PeriodRequest{From: new(validFrom)}},
		{"empty preset", models.PeriodRequest{Preset: new("")}},
		{"unknown preset", models.PeriodRequest{Preset: new("fortnight")}},
		{
			"preset with empty bound",
			models.PeriodRequest{Preset: new("today"), From: new("")},
		},
		{
			"preset with bounds",
			models.PeriodRequest{
				Preset: new("today"),
				From:   new(validFrom),
				To:     new(validTo),
			},
		},
		{
			"empty preset with bounds",
			models.PeriodRequest{
				Preset: new(""),
				From:   new(validFrom),
				To:     new(validTo),
			},
		},
		{
			"too long",
			models.PeriodRequest{
				From: new(validFrom),
				To:   new("2025-01-01T00:00:00.000000001Z"),
			},
		},
		{
			"subnanosecond precision",
			models.PeriodRequest{
				From: new(validFrom),
				To:   new("2025-01-01T00:00:00.0000000001Z"),
			},
		},
		{
			"equal",
			models.PeriodRequest{
				From: new(validFrom),
				To:   new("2024-01-01T01:00:00+01:00"),
			},
		},
		{
			"reversed",
			models.PeriodRequest{From: new(validTo), To: new(validFrom)},
		},
		{
			"missing offset",
			models.PeriodRequest{
				From: new("2024-01-01T00:00:00"),
				To:   new(validTo),
			},
		},
		{
			"single digit hour",
			models.PeriodRequest{
				From: new("2024-01-01T0:00:00Z"),
				To:   new(validTo),
			},
		},
		{
			"invalid hour",
			models.PeriodRequest{
				From: new("2024-01-01T24:00:00Z"),
				To:   new(validTo),
			},
		},
		{
			"invalid offset hour",
			models.PeriodRequest{
				From: new("2024-01-01T00:00:00+24:00"),
				To:   new(validTo),
			},
		},
		{
			"invalid offset minute",
			models.PeriodRequest{
				From: new(validFrom),
				To:   new("2025-01-01T00:00:00+00:60"),
			},
		},
		{
			"fraction comma",
			models.PeriodRequest{
				From: new("2024-01-01T00:00:00,1Z"),
				To:   new(validTo),
			},
		},
		{
			"year outside UTC range",
			models.PeriodRequest{
				From: new("0000-01-01T00:00:00+01:00"),
				To:   new(validTo),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := models.ResolvePeriod(true, "", &tt.request, time.Now())
			require.Error(t, err)
		})
	}
}

func TestResolvePeriodReportWithoutPeriod(t *testing.T) {
	t.Parallel()

	base := time.Now()
	period, err := models.ResolvePeriod(false, models.PeriodToday, nil, base)
	require.NoError(t, err)
	require.Nil(t, period)

	_, err = models.ResolvePeriod(false, "", &models.PeriodRequest{}, base)
	require.Error(t, err)
}
