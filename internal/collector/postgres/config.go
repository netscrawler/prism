package postgres

import (
	"errors"
	"time"

	"support_bot/internal/connection"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config хранит параметры подключения коллектора.
type Config = connection.PostgresConfig

// withDefaults: теги env-default не работают для значений map, поэтому дефолты тут.
func withDefaults(c Config) Config {
	if c.ReadOnly == nil {
		t := true

		c.ReadOnly = &t
	}

	if c.StatementTimeout == 0 {
		c.StatementTimeout = 30 * time.Second
	}

	if c.MaxConns == 0 {
		c.MaxConns = 4
	}

	return c
}

// poolConfig создаёт настройки пула с ограничением прав и числа соединений.
func poolConfig(cfg Config) (*pgxpool.Config, error) {
	cfg = withDefaults(cfg)

	pc, err := pgxpool.ParseConfig(cfg.DSN.Value())
	if err != nil {
		return nil, errors.New("parse dsn: invalid connection settings")
	}

	secret.Register(cfg.DSN, secret.String(pc.ConnConfig.Password))

	pc.MaxConns = cfg.MaxConns

	if *cfg.ReadOnly {
		pc.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	}

	return pc, nil
}
