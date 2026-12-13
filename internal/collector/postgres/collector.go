// Package postgres выполняет SQL напрямую в Postgres-базах из конфига.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// txBeginner открывает транзакцию для запроса; интерфейс позволяет подменить пул в тесте.
type txBeginner interface {
	// BeginTx открывает транзакцию PostgreSQL с заданными параметрами.
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// target связывает пул соединений с таймаутом запросов.
type target struct {
	// pool открывает транзакции к выбранной базе.
	pool txBeginner
	// timeout ограничивает выполнение SQL-запроса.
	timeout time.Duration
}

// Collector выполняет SQL-запросы в настроенных базах PostgreSQL.
type Collector struct {
	// dbs сопоставляет имена источников с подключениями.
	dbs map[string]target
	// pools хранит открытые пулы для закрытия при остановке.
	pools []*pgxpool.Pool
}

// New создаёт пулы для настроенных баз и допускает временную недоступность базы.
func New(
	ctx context.Context,
	cfgs map[string]Config,
	log *slog.Logger,
) (*Collector, error) {
	c := &Collector{dbs: make(map[string]target, len(cfgs))}

	for name, cfg := range cfgs {
		pc, err := poolConfig(cfg)
		if err != nil {
			c.Close()

			return nil, fmt.Errorf("database %q: %w", name, err)
		}

		pool, err := pgxpool.NewWithConfig(ctx, pc)
		if err != nil {
			c.Close()

			return nil, fmt.Errorf("database %q: %w", name, err)
		}

		c.pools = append(c.pools, pool)
		c.dbs[name] = target{
			pool:    pool,
			timeout: cfg.withDefaults().StatementTimeout,
		}

		// Бот должен стартовать, даже если база недоступна.
		if err := pool.Ping(ctx); err != nil {
			log.WarnContext(ctx, "postgres collector: ping failed",
				slog.String("database", name), slog.Any("error", err))
		}
	}

	return c, nil
}

// Close закрывает все пулы соединений коллектора.
func (c *Collector) Close() {
	for _, p := range c.pools {
		p.Close()
	}
}

// Fetch выполняет SQL в транзакции только для чтения и возвращает строки с нормализованными типами.
func (c *Collector) Fetch(
	ctx context.Context,
	db, sql string,
	params map[string]string,
) ([]map[string]any, error) {
	t, ok := c.dbs[db]
	if !ok {
		return nil, fmt.Errorf("unknown database %q", db)
	}

	// Только чтение и никогда Commit: любая запись откатывается (граница безопасности).
	tx, err := t.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}

	defer func() {
		if rollbackErr := tx.Rollback(
			ctx,
		); rollbackErr != nil &&
			!errors.Is(rollbackErr, pgx.ErrTxClosed) {
			slog.ErrorContext(
				ctx,
				"postgres collector rollback failed",
				slog.Any("error", rollbackErr),
			)
		}
	}()

	// SET не принимает bind-параметры, поэтому число подставляем сами.
	if _, err = tx.Exec(
		ctx,
		fmt.Sprintf(
			"SET LOCAL statement_timeout = %d",
			t.timeout.Milliseconds(),
		),
	); err != nil {
		return nil, fmt.Errorf("set statement_timeout: %w", err)
	}

	args := make(pgx.NamedArgs, len(params))
	for k, v := range params {
		args[k] = v
	}

	rows, err := tx.Query(ctx, sql, args)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}

	res, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return nil, fmt.Errorf("collect rows: %w", err)
	}

	// Нормализация как у Metabase-коллектора: numeric/time/uuid -> float64/строки.
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("marshal rows: %w", err)
	}

	out := []map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("unmarshal rows: %w", err)
	}

	return out, nil
}
