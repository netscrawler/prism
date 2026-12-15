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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type (
	// Collector выполняет SQL-запросы в настроенных базах PostgreSQL.
	Collector struct {
		provider connection.Provider
		openPool func(context.Context, *pgxpool.Config) (queryPool, error)

		mu       sync.Mutex
		dbs      map[string]*target
		closed   bool
		draining sync.WaitGroup
	}

	// target связывает пул со снимком подключения и учитывает принятые запросы.
	target struct {
		id       pgtype.UUID
		revision int64
		pool     queryPool
		timeout  time.Duration
		secrets  []secret.String
		users    sync.WaitGroup
	}

	txBeginner interface {
		BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
	}

	queryPool interface {
		txBeginner
		Close()
	}
)

// NewWithProvider создаёт коллектор, открывающий пулы при первом запросе.
func NewWithProvider(provider connection.Provider) *Collector {
	return &Collector{
		provider: provider,
		openPool: func(ctx context.Context, cfg *pgxpool.Config) (queryPool, error) {
			return pgxpool.NewWithConfig(ctx, cfg)
		},
		dbs: make(map[string]*target),
	}
}

// Close прекращает приём запросов и закрывает все пулы после возврата соединений.
func (c *Collector) Close() {
	c.mu.Lock()

	c.closed = true
	for _, t := range c.dbs {
		c.retire(t)
	}

	clear(c.dbs)
	c.mu.Unlock()

	c.draining.Wait()
}

func (c *Collector) acquire(ctx context.Context, name string) (*target, error) {
	// Снимок и смена пула сериализованы, иначе запоздалый снимок
	// мог бы вернуть уже заменённый пул.
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, errors.New("postgres collector is closed")
	}

	current := c.dbs[name]

	entry, err := c.provider.Get(ctx, connection.Postgres, name)
	if errors.Is(err, connection.ErrNotFound) {
		c.remove(name, current)

		return nil, fmt.Errorf("unknown database %q", name)
	}

	if err != nil {
		return nil, fmt.Errorf("load postgres connection %q: %w", name, err)
	}

	if current != nil && current.id == entry.ID &&
		current.revision == entry.Revision {
		current.users.Add(1)

		return current, nil
	}

	c.remove(name, current)

	t, err := c.openTarget(ctx, entry)
	if err != nil {
		return nil, fmt.Errorf("database %q: %w", name, err)
	}

	t.users.Add(1)

	c.dbs[name] = t

	return t, nil
}

func (c *Collector) acquireSnapshot(
	ctx context.Context,
	entry connection.Entry,
) (*target, func(), error) {
	if _, err := collector.SourceConfig[Config](
		entry,
		connection.Postgres,
	); err != nil {
		return nil, nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, nil, errors.New("postgres collector is closed")
	}

	current := c.dbs[entry.Name]
	if current != nil && current.id == entry.ID &&
		current.revision == entry.Revision {
		current.users.Add(1)

		return current, current.users.Done, nil
	}

	// Принятый снимок не заменяет пул, которым пользуются текущие запросы.
	t, err := c.openTarget(ctx, entry)
	if err != nil {
		return nil, nil, fmt.Errorf("database %q: %w", entry.Name, err)
	}

	t.users.Add(1)
	c.retire(t)

	return t, t.users.Done, nil
}

func (c *Collector) openTarget(
	ctx context.Context,
	entry connection.Entry,
) (*target, error) {
	cfg, ok := entry.Config.(Config)
	if !ok {
		return nil, errors.New("invalid postgres connection configuration")
	}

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
		id:       entry.ID,
		revision: entry.Revision,
		pool:     pool,
		timeout:  withDefaults(cfg).StatementTimeout,
		secrets:  secrets,
	}, nil
}

// remove прекращает выдачу заменённого пула до ожидания принятых запросов.
func (c *Collector) remove(name string, t *target) {
	if t == nil {
		return
	}

	delete(c.dbs, name)
	c.retire(t)
}

// retire вызывается под mu, когда новые запросы уже не могут взять t.
func (c *Collector) retire(t *target) {
	c.draining.Go(func() {
		t.users.Wait()
		t.pool.Close()
	})
}
