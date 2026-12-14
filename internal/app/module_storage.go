package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"support_bot/internal/config"
	"support_bot/internal/pkg/logger"
	"support_bot/internal/postgres"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
)

const (
	requiredSchemaVersion = 2
	schemaUpgradeHelp     = "v2 requires a clean database (docs/system/v2-release.md)"
)

// storageModule регистрирует зависимости этого компонента в контейнере приложения.
var storageModule = fx.Module(
	"storage",
	fx.Provide(newAppContext, newDB),
	// Проверка схемы должна пройти до создания остальных компонентов.
	fx.Invoke(func(*postgres.DB) {}),
)

// newAppContext создаёт контекст приложения, отменяемый при его остановке.
func newAppContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())

	return ctx, cancel
}

// newDB открывает основную БД и регистрирует закрытие пула при остановке приложения.
func newDB(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
	lc fx.Lifecycle,
) (*postgres.DB, error) {
	connCtx, cancel := context.WithTimeout(ctx, cfg.Database.DatabaseConnect)
	defer cancel()

	connCtx = logger.AppendCtx(
		connCtx,
		slog.Any("function", "connecting to database"),
	)

	rdb, err := postgres.New(connCtx, cfg.Database, log)
	if err != nil {
		log.ErrorContext(
			connCtx,
			"unable to create connection",
			slog.Any("error", err),
		)

		return nil, err
	}

	if err := checkSchemaVersion(connCtx, rdb.GetConn()); err != nil {
		return nil, errors.Join(err, rdb.Stop(connCtx))
	}

	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			return rdb.Stop(ctx)
		},
	})

	return rdb, nil
}

func checkSchemaVersion(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
},
) error {
	var version int

	if err := db.QueryRow(
		ctx,
		"select version from schema_info where (select count(*) from schema_info) = 1",
	).
		Scan(&version); err != nil {
		return fmt.Errorf(
			"database schema v1/unknown; %s: %w",
			schemaUpgradeHelp,
			err,
		)
	}

	if version != requiredSchemaVersion {
		return fmt.Errorf(
			"database schema v1/unknown (version %d); %s",
			version,
			schemaUpgradeHelp,
		)
	}

	return nil
}
