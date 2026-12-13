// Package collector_test проверяет контракты сбора данных через публичный API.
package collector_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"support_bot/internal/collector"
	cmock "support_bot/internal/collector/mock"
	"support_bot/internal/metrics"
	"support_bot/internal/models"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// TestCollect проверяет сбор данных из поддерживаемых типов источников.
func TestCollect(t *testing.T) {
	t.Parallel()

	th := slog.NewTextHandler(
		os.Stdout,
		&slog.HandlerOptions{Level: slog.LevelDebug},
	)
	l := slog.New(th)

	t.Run("one query", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()

		df := &cmock.MockDataFetcher{}

		card := models.Card{
			Title:    "card1",
			CardUUID: "uuid1",
			Type:     models.CollectTypeMetabase,
		}

		df.On("Fetch", ctx, "uuid1", mock.Anything).Return([]map[string]any{
			{"field": "value1"},
		}, nil)

		c := collector.NewCollector(
			0,
			collector.Fetchers{
				models.CollectTypeMetabase: collector.IgnoreQuery(df),
			},
			l,
		)

		result, err := c.Collect(ctx, card)

		require.NoError(t, err)
		assert.Len(t, result, 1)
		assert.Equal(t, "value1", result["card1"][0]["field"])

		df.AssertExpectations(t)
	})

	t.Run("pg card", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()

		pg := &cmock.MockQueryFetcher{}
		params := map[string]string{"a": "b"}
		card := models.Card{
			Title:    "card1",
			CardUUID: "analytics",
			Type:     models.CollectTypePostgres,
			Query:    "select 1",
			Params:   params,
		}

		pg.On("Fetch", ctx, "analytics", "select 1", params).
			Return([]map[string]any{{"field": "pg"}}, nil)

		c := collector.NewCollector(
			0,
			collector.Fetchers{models.CollectTypePostgres: pg},
			l,
		)

		result, err := c.Collect(ctx, card)

		require.NoError(t, err)
		assert.Equal(t, "pg", result["card1"][0]["field"])
		pg.AssertExpectations(t)
	})

	t.Run("prom card", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()

		prom := &cmock.MockQueryFetcher{}
		params := map[string]string{"a": "b"}
		card := models.Card{
			Title:    "card1",
			CardUUID: "main",
			Type:     models.CollectTypePrometheus,
			Query:    "up",
			Params:   params,
		}

		prom.On("Fetch", ctx, "main", "up", params).
			Return([]map[string]any{{"field": "prom"}}, nil)

		c := collector.NewCollector(
			0,
			collector.Fetchers{models.CollectTypePrometheus: prom},
			l,
		)

		result, err := c.Collect(ctx, card)

		require.NoError(t, err)
		assert.Equal(t, "prom", result["card1"][0]["field"])
		prom.AssertExpectations(t)
	})

	t.Run("grafana alerts card", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()

		alerts := &cmock.MockQueryFetcher{}
		params := map[string]string{"a": "b"}
		card := models.Card{
			Title:    "card1",
			CardUUID: "ops",
			Type:     models.CollectTypeGrafanaAlerts,
			Query:    "active",
			Params:   params,
		}

		alerts.On("Fetch", ctx, "ops", "active", params).
			Return([]map[string]any{{"field": "alerts"}}, nil)

		c := collector.NewCollector(
			0,
			collector.Fetchers{models.CollectTypeGrafanaAlerts: alerts},
			l,
		)

		result, err := c.Collect(ctx, card)

		require.NoError(t, err)
		assert.Equal(t, "alerts", result["card1"][0]["field"])
		alerts.AssertExpectations(t)
	})

	t.Run("zabbix card", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()

		zbx := &cmock.MockQueryFetcher{}
		params := map[string]string{"a": "b"}
		card := models.Card{
			Title: "card1", CardUUID: "host1", Type: models.CollectTypeZabbix,
			Query: "item.key", Params: params,
		}

		zbx.On("Fetch", ctx, "host1", "item.key", params).
			Return([]map[string]any{{"field": "zabbix"}}, nil)

		c := collector.NewCollector(
			0,
			collector.Fetchers{models.CollectTypeZabbix: zbx},
			l,
		)

		result, err := c.Collect(ctx, card)

		require.NoError(t, err)
		assert.Equal(t, "zabbix", result["card1"][0]["field"])
		zbx.AssertExpectations(t)
	})

	t.Run("many query", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		df := &cmock.MockDataFetcher{}

		cards := []models.Card{
			{
				Title:    "card1",
				CardUUID: "uuid1",
				Type:     models.CollectTypeMetabase,
			},
			{
				Title:    "card2",
				CardUUID: "uuid2",
				Type:     models.CollectTypeMetabase,
			},
			{
				Title:    "card3",
				CardUUID: "uuid3",
				Type:     models.CollectTypeMetabase,
			},
		}

		for _, card := range cards {
			uuid := card.CardUUID
			df.On("Fetch", ctx, uuid, mock.Anything).
				Run(func(_ mock.Arguments) {
					time.Sleep(1 * time.Second)
				}).
				Return([]map[string]any{{"field": "value_" + uuid}}, nil)
		}

		c := collector.NewCollector(
			3,
			collector.Fetchers{
				models.CollectTypeMetabase: collector.IgnoreQuery(df),
			},
			l,
		)

		start := time.Now()
		result, err := c.Collect(ctx, cards...)
		duration := time.Since(start)

		require.NoError(t, err)
		assert.Len(t, result, 3)

		for _, card := range cards {
			assert.Equal(
				t,
				"value_"+card.CardUUID,
				result[card.Title][0]["field"],
			)
		}

		df.AssertExpectations(t)

		assert.Less(t, duration.Seconds(), 1.5, "Tasks should run in parallel")
	})

	t.Run("many query with one err", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		df := &cmock.MockDataFetcher{}

		cards := []models.Card{
			{
				Title:    "card1",
				CardUUID: "uuid1",
				Type:     models.CollectTypeMetabase,
			},
			{
				Title:    "card2",
				CardUUID: "uuid2",
				Type:     models.CollectTypeMetabase,
			},
		}

		df.On("Fetch", ctx, "uuid1", mock.Anything).Run(func(_ mock.Arguments) {
			time.Sleep(1 * time.Second)
		}).Return([]map[string]any{{"field": "value_" + "uuid1"}}, nil)

		df.On("Fetch", ctx, "uuid2", mock.Anything).Run(func(_ mock.Arguments) {
			time.Sleep(1 * time.Second)
		}).Return(nil, errors.New("some error"))

		c := collector.NewCollector(
			3,
			collector.Fetchers{
				models.CollectTypeMetabase: collector.IgnoreQuery(df),
			},
			l,
		)

		start := time.Now()
		result, err := c.Collect(ctx, cards...)
		duration := time.Since(start)

		require.EqualError(t, err, "some error")
		assert.Len(t, result, 2)

		assert.Equal(t, "value_uuid1", result["card1"][0]["field"])
		assert.Empty(t, result["card2"])

		df.AssertExpectations(t)

		assert.Less(t, duration.Seconds(), 1.5, "Tasks should run in parallel")
	})
	t.Run("single collector multiple goroutines", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		df := &cmock.MockDataFetcher{}

		cards1 := []models.Card{
			{
				Title:    "card1",
				CardUUID: "uuid1",
				Type:     models.CollectTypeMetabase,
			},
			{
				Title:    "card2",
				CardUUID: "uuid2",
				Type:     models.CollectTypeMetabase,
			},
		}
		cards2 := []models.Card{
			{
				Title:    "card3",
				CardUUID: "uuid3",
				Type:     models.CollectTypeMetabase,
			},
			{
				Title:    "card4",
				CardUUID: "uuid4",
				Type:     models.CollectTypeMetabase,
			},
		}

		for _, card := range append(cards1, cards2...) {
			df.On("Fetch", ctx, card.CardUUID, mock.Anything).
				Run(func(_ mock.Arguments) {
					time.Sleep(
						200 * time.Millisecond,
					) // симуляция долгой работы
				}).
				Return([]map[string]any{{"field": "value_" + card.CardUUID}}, nil)
		}

		c := collector.NewCollector(
			2,
			collector.Fetchers{
				models.CollectTypeMetabase: collector.IgnoreQuery(df),
			},
			slog.Default(),
		)

		start := time.Now()

		var wg sync.WaitGroup

		var (
			result1, result2 map[string][]map[string]any
			err1, err2       error
		)

		wg.Go(func() {
			result1, err1 = c.Collect(ctx, cards1...)
		})

		wg.Go(func() {
			result2, err2 = c.Collect(ctx, cards2...)
		})

		wg.Wait()

		duration := time.Since(start)

		assert.NoError(t, err1)
		assert.NoError(t, err2)
		assert.Len(t, result1, 2)
		assert.Len(t, result2, 2)

		for _, card := range cards1 {
			expected := "value_" + card.CardUUID
			assert.Equal(
				t,
				expected,
				result1[card.Title][0]["field"],
				"card in result1",
			)
		}

		for _, card := range cards2 {
			expected := "value_" + card.CardUUID
			assert.Equal(
				t,
				expected,
				result2[card.Title][0]["field"],
				"card in result2",
			)
		}

		assert.Less(
			t,
			duration.Seconds(),
			0.6,
			"Semaphore should limit concurrent execution",
		)

		df.AssertExpectations(t)
	})
	t.Run(
		"semaphore enforces parallelism across goroutines",
		func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			df := &cmock.MockDataFetcher{}

			cards := []models.Card{
				{
					Title:    "card1",
					CardUUID: "uuid1",
					Type:     models.CollectTypeMetabase,
				},
				{
					Title:    "card2",
					CardUUID: "uuid2",
					Type:     models.CollectTypeMetabase,
				},
				{
					Title:    "card3",
					CardUUID: "uuid3",
					Type:     models.CollectTypeMetabase,
				},
				{
					Title:    "card4",
					CardUUID: "uuid4",
					Type:     models.CollectTypeMetabase,
				},
				{
					Title:    "card5",
					CardUUID: "uuid5",
					Type:     models.CollectTypeMetabase,
				},
				{
					Title:    "card6",
					CardUUID: "uuid6",
					Type:     models.CollectTypeMetabase,
				},
			}

			var mu sync.Mutex

			currentRunning := 0
			maxRunning := 0

			for _, card := range cards {
				uuid := card.CardUUID
				df.On("Fetch", ctx, uuid, mock.Anything).
					Run(func(_ mock.Arguments) {
						mu.Lock()

						currentRunning++
						if currentRunning > maxRunning {
							maxRunning = currentRunning
						}

						mu.Unlock()

						time.Sleep(100 * time.Millisecond)

						mu.Lock()

						currentRunning--

						mu.Unlock()
					}).
					Return([]map[string]any{{"field": "value_" + uuid}}, nil)
			}

			c := collector.NewCollector(
				3,
				collector.Fetchers{
					models.CollectTypeMetabase: collector.IgnoreQuery(df),
				},
				slog.Default(),
			)

			var wg sync.WaitGroup

			var (
				result1, result2 map[string][]map[string]any
				err1, err2       error
			)

			wg.Go(func() {
				result1, err1 = c.Collect(ctx, cards[:3]...)
			})
			wg.Go(func() {
				result2, err2 = c.Collect(ctx, cards[3:]...)
			})

			wg.Wait()

			assert.NoError(t, err1)
			assert.NoError(t, err2)
			assert.Len(t, result1, 3)
			assert.Len(t, result2, 3)

			for _, card := range cards {
				expected := "value_" + card.CardUUID
				if val, ok := result1[card.Title]; ok {
					assert.Equal(t, expected, val[0]["field"])
				}

				if val, ok := result2[card.Title]; ok {
					assert.Equal(t, expected, val[0]["field"])
				}
			}

			assert.LessOrEqual(
				t,
				maxRunning,
				3,
				"Semaphore should enforce max parallelism",
			)

			df.AssertExpectations(t)
		},
	)
}

// Не parallel: сравнивает глобальный счётчик до/после.
func TestCollectErrorMetric(t *testing.T) {
	pg := &cmock.MockQueryFetcher{}
	pg.On("Fetch", mock.Anything, "analytics", "select 1", mock.Anything).
		Return(nil, errors.New("boom"))

	card := models.Card{
		Title:    "c",
		CardUUID: "analytics",
		Type:     models.CollectTypePostgres,
		Query:    "select 1",
	}
	c := metrics.CollectorErrors.WithLabelValues("pg", "daily", "c", "other")
	before := testutil.ToFloat64(c)

	l := slog.New(slog.DiscardHandler)
	col := collector.NewCollector(
		0,
		collector.Fetchers{models.CollectTypePostgres: pg},
		l,
	)
	_, err := col.Collect(metrics.WithReport(t.Context(), "daily"), card)

	require.Error(t, err)
	assert.InDelta(t, 1, testutil.ToFloat64(c)-before, 0)
}

// TestCollectUnknownType проверяет отказ для неизвестного типа источника.
func TestCollectUnknownType(t *testing.T) {
	t.Parallel()

	c := collector.NewCollector(0, nil, slog.New(slog.DiscardHandler))
	_, err := c.Collect(t.Context(), models.Card{Title: "c", Type: "nope"})

	require.EqualError(t, err, "unknown fetcher type nope")
}

// cardFake запоминает карточку и вызовы методов тестового сборщика.
type cardFake struct {
	// fetchCalls — число вызовов обычного метода сбора.
	fetchCalls int
	// got — карточка, переданная сборщику.
	got models.Card
}

// Fetch учитывает обычный вызов сбора данных.
func (f *cardFake) Fetch(
	context.Context, string, string, map[string]string,
) ([]map[string]any, error) {
	f.fetchCalls++

	return []map[string]any{{"via": "fetch"}}, nil
}

// FetchCard запоминает переданную карточку целиком.
func (f *cardFake) FetchCard(
	_ context.Context,
	card models.Card,
) ([]map[string]any, error) {
	f.got = card

	return []map[string]any{{"via": "card"}}, nil
}

// plainFake реализует только QueryFetcher.
type plainFake struct {
	// calls — число вызовов тестового сборщика.
	calls int
}

// Fetch учитывает вызов сборщика без поддержки карточки.
func (f *plainFake) Fetch(
	context.Context, string, string, map[string]string,
) ([]map[string]any, error) {
	f.calls++

	return []map[string]any{{"via": "fetch"}}, nil
}

// TestCollect_CardFetcher проверяет передачу карточки сборщику, который поддерживает полный запрос.
func TestCollect_CardFetcher(t *testing.T) {
	t.Parallel()

	cf := &cardFake{}
	pf := &plainFake{}

	c := collector.NewCollector(0, collector.Fetchers{
		models.CollectTypeHTTP:     cf,
		models.CollectTypeMetabase: pf,
	}, slog.Default())

	ds, err := c.Collect(t.Context(),
		models.Card{
			Title: "a", Type: models.CollectTypeHTTP, CardUUID: "src",
			Options: []byte(`{"format":"csv"}`), Secret: "tok",
		},
		models.Card{Title: "b", Type: models.CollectTypeMetabase},
	)
	require.NoError(t, err)

	assert.Equal(t, 0, cf.fetchCalls)
	assert.JSONEq(t, `{"format":"csv"}`, string(cf.got.Options))
	assert.Equal(t, "tok", cf.got.Secret)
	assert.Equal(t, "card", ds["a"][0]["via"])
	assert.Equal(t, 1, pf.calls)
}
