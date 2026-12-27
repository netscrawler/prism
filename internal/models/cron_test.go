// Package models_test проверяет доменные модели через публичный API.
package models_test

import (
	"testing"

	"prism/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewCron проверяет принятие стандартного cron-выражения и отказ для неверного.
func TestNewCron(t *testing.T) {
	t.Parallel()

	t.Run("valid cron", func(t *testing.T) {
		t.Parallel()
		assert.New(t)

		c, err := models.NewCron("* * * * *")

		require.NoError(t, err)
		assert.Equal(
			t,
			models.CronVO("* * * * *"),
			c,
			"cron must be equal to '* * * * *'",
		)
	})

	t.Run("valid cron with minutes", func(t *testing.T) {
		t.Parallel()
		assert.New(t)

		c, err := models.NewCron("5 * * * *")

		require.NoError(t, err)
		assert.Equal(
			t,
			models.CronVO("5 * * * *"),
			c,
			"cron must be equal to '5 * * * *'",
		)
	})

	t.Run("valid cron with min and hours", func(t *testing.T) {
		t.Parallel()
		assert.New(t)

		c, err := models.NewCron("5 1 * * *")

		require.NoError(t, err)
		assert.Equal(
			t,
			models.CronVO("5 1 * * *"),
			c,
			"cron must be equal to '5 1 * * *'",
		)
	})

	t.Run("valid cron with /", func(t *testing.T) {
		t.Parallel()
		assert.New(t)

		c, err := models.NewCron("5 0/10 * * *")

		require.NoError(t, err)
		assert.Equal(
			t,
			models.CronVO("5 0/10 * * *"),
			c,
			"cron must be equal to '5 0/10 * * *'",
		)
	})

	t.Run("invalid cron", func(t *testing.T) {
		t.Parallel()
		assert.New(t)

		_, err := models.NewCron("* * *")

		if assert.Error(t, err) {
			assert.Equal(t, models.ErrInvalidCron, err, "expected error")
		}
	})
}

func TestCronCalendar(t *testing.T) {
	t.Parallel()

	for _, expression := range []string{"0 8 31 2 *", "0 8 31 4 *", "0 8 30,31 2 *", "0 8 31 FEB ?"} {
		_, err := models.NewCron(expression)
		require.ErrorIs(t, err, models.ErrImpossibleCronDate, expression)
	}

	for _, expression := range []string{"0 8 30 4 *", "0 8 31 4,5 *", "0 8 29 2 *", "0 8 31 2 1", "0 8 31 2 0-6"} {
		_, err := models.NewCron(expression)
		require.NoError(t, err, expression)
	}
}
