// Package collector задаёт общий контракт сбора данных для отчётов.
package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/models"
)

// Лимиты параллельного сбора данных отчёта.
const (
	// SourceParallelism задаёт предел одновременных запросов к источникам отчётов.
	SourceParallelism = 30

	// defaultParallelCollectors ограничивает число одновременных запросов к источникам.
	defaultParallelCollectors = 32
)

// DataFetcher получает данные из именованного источника без текста запроса.
type DataFetcher interface {
	// Fetch получает строки из именованного источника по строковым параметрам.
	Fetch(
		ctx context.Context,
		target string,
		params map[string]string,
	) ([]map[string]any, error)
}

// QueryFetcher выполняет запрос query в именованном источнике target.
type QueryFetcher interface {
	// Fetch выполняет текст запроса в именованном источнике с параметрами карточки.
	Fetch(
		ctx context.Context,
		target, query string,
		params map[string]string,
	) ([]map[string]any, error)
}

// CardFetcher получает карточку целиком (options, secret).
type CardFetcher interface {
	// FetchCard получает строки по карточке вместе с её настройками.
	FetchCard(ctx context.Context, card models.Card) ([]map[string]any, error)
}

// Fetchers — реестр источников по типу карточки.
type Fetchers map[string]QueryFetcher

// ignoreQuery адаптирует источник без текста запроса к интерфейсу [QueryFetcher].
type ignoreQuery struct {
	// f получает данные из источника.
	f DataFetcher
}

// Fetch передаёт запрос источнику, игнорируя текст запроса карточки.
func (q ignoreQuery) Fetch(
	ctx context.Context,
	target, _ string,
	params map[string]string,
) ([]map[string]any, error) {
	return q.f.Fetch(ctx, target, params)
}

// IgnoreQuery адаптирует источник без текста запроса к [QueryFetcher].
func IgnoreQuery(f DataFetcher) QueryFetcher { return ignoreQuery{f} }

// Collector собирает данные карточек через зарегистрированные источники.
type Collector struct {
	// fetchers сопоставляет тип карточки с источником данных.
	fetchers Fetchers
	// log записывает события сбора данных.
	log *slog.Logger
	// parallel ограничивает число одновременно выполняемых запросов.
	parallel chan struct{}
}

// NewCollector создаёт коллектор с ограничением параллельных запросов.
func NewCollector(
	parallel uint8,
	fetchers Fetchers,
	log *slog.Logger,
) *Collector {
	l := log.With(slog.Any("module", "collector"))

	if parallel == 0 {
		parallel = defaultParallelCollectors
	}

	l.Info("create collector", slog.Any("parallel_query", parallel))

	return &Collector{
		fetchers: fetchers,
		log:      l,
		parallel: make(chan struct{}, parallel),
	}
}

// Collect собирает карточки параллельно и возвращает доступные результаты вместе с ошибками.
func (c *Collector) Collect(
	ctx context.Context,
	cards ...models.Card,
) (models.Dataset, error) {
	start := time.Now()

	c.log.InfoContext(ctx, "Start collecting data")

	defer func() {
		c.log.InfoContext(
			ctx,
			"Finish collecting data",
			slog.Any("time elapsed", time.Since(start)),
		)
	}()

	if len(cards) == 0 {
		c.log.ErrorContext(ctx, "empty card list")

		return nil, ErrEmtyCard
	}

	collected := make(models.Dataset)

	var wg sync.WaitGroup

	resChan, errChan := c.collect(ctx, &wg, cards...)

	wg.Wait()
	close(resChan)
	close(errChan)

	for r := range resChan {
		c.log.DebugContext(
			ctx,
			"collecting data from card",
			slog.Any("card_name", r.Name),
		)

		collected[r.Name] = r.Data
	}

	var collectError error

	for err := range errChan {
		c.log.DebugContext(
			ctx,
			"error while collecting data from card",
			slog.Any("error", err),
		)

		collectError = errors.Join(collectError, err)
	}

	return collected, collectError
}

// res передаёт результат одной карточки из фонового запроса.
type res struct {
	// Name задаёт имя набора данных в итоговом результате.
	Name string
	// Data содержит строки, полученные из источника.
	Data []map[string]any
}

// collect запускает запросы карточек и возвращает каналы результатов и ошибок.
func (c *Collector) collect(
	ctx context.Context,
	wg *sync.WaitGroup,
	cards ...models.Card,
) (chan res, chan error) {
	resChan := make(chan res, len(cards))
	errChan := make(chan error, len(cards))

	for _, crd := range cards {
		wg.Add(1)

		c.parallel <- struct{}{}

		go func(crd models.Card) {
			defer wg.Done()
			defer func() { <-c.parallel }()

			f := c.fetchers[crd.Type]

			fetchStart := time.Now()

			var (
				data []map[string]any
				err  error
			)

			// Источники с [CardFetcher] получают полную карточку с настройками и секретами.
			if f == nil {
				err = fmt.Errorf("unknown fetcher type %s", crd.Type)
			} else if cf, ok := f.(CardFetcher); ok {
				data, err = cf.FetchCard(ctx, crd)
			} else {
				data, err = f.Fetch(ctx, crd.CardUUID, crd.Query, crd.Params)
			}

			rep := metrics.ReportFrom(ctx)

			metrics.CollectorDuration.WithLabelValues(crd.Type, rep, crd.Title).
				Observe(time.Since(fetchStart).Seconds())

			if err != nil {
				metrics.CollectorErrors.WithLabelValues(crd.Type, rep, crd.Title, metrics.Reason(err)).
					Inc()
				c.log.ErrorContext(
					ctx,
					"Error while fetching data",
					slog.Any("card", crd),
					slog.Any("error", err),
				)

				errChan <- err
			}

			resChan <- res{Name: crd.Title, Data: data}
		}(crd)
	}

	return resChan, errChan
}
