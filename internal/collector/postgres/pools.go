package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type (
	// Collector выполняет SQL-запросы в настроенных базах PostgreSQL.
	Collector struct {
		openPool func(context.Context, *pgxpool.Config) (queryPool, error)

		mu       sync.Mutex
		closed   bool
		draining sync.WaitGroup
	}

	// target хранит пул и настройки одного запроса по принятому снимку.
	target struct {
		pool    queryPool
		timeout time.Duration
		secrets []secret.String
	}

	queryPool interface {
		BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
		Close()
	}
)

// New создаёт коллектор с отдельным пулом для каждого запроса.
func New() *Collector {
	return &Collector{
		openPool: func(ctx context.Context, cfg *pgxpool.Config) (queryPool, error) {
			return pgxpool.NewWithConfig(ctx, cfg)
		},
	}
}

// Close прекращает приём запросов и закрывает все пулы после возврата соединений.
func (c *Collector) Close() {
	c.mu.Lock()

	c.closed = true
	c.mu.Unlock()

	c.draining.Wait()
}

func (c *Collector) acquireSnapshot(
	ctx context.Context,
	entry connection.Entry,
) (*target, func(), error) {
	cfg, err := collector.SourceConfig[Config](entry, connection.Postgres)
	if err != nil {
		return nil, nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, nil, errors.New("postgres collector is closed")
	}

	t, err := c.openTarget(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("database %q: %w", entry.Name, err)
	}

	// Close ждёт и текущий запрос, и асинхронное закрытие его пула.
	c.draining.Add(1)

	release := func() {
		go func() {
			defer c.draining.Done()

			t.pool.Close()
		}()
	}

	return t, release, nil
}

func (c *Collector) openTarget(
	ctx context.Context,
	cfg Config,
) (*target, error) {
	pc, err := poolConfig(cfg)
	if err != nil {
		return nil, err
	}

	secrets := []secret.String{cfg.DSN, secret.String(pc.ConnConfig.Password)}

	pool, err := c.openPool(ctx, pc)
	if err != nil {
		return nil, secret.RedactError(err, secrets...)
	}

	return &target{
		pool:    pool,
		timeout: withDefaults(cfg).StatementTimeout,
		secrets: secrets,
	}, nil
}
