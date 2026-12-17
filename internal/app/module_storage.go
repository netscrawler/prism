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
	conn, err := openDB(ctx, cfg.Database, log)
	if err != nil {
		return nil, err
	}

	initCtx, cancel := context.WithTimeout(ctx, cfg.Database.DatabaseConnect)
	defer cancel()

	if err := bootstrapAdmin(
		initCtx,
		conn.GetConn(),
		cfg.Web.Enabled,
	); err != nil {
		return nil, errors.Join(err, conn.Stop(ctx))
	}

	lc.Append(fx.Hook{OnStop: conn.Stop})

	return conn, nil
}

// openDB проверяет версию схемы до первой записи в любом режиме запуска.
func openDB(
	ctx context.Context,
	cfg postgres.Config,
	log *slog.Logger,
) (*postgres.DB, error) {
	connCtx, cancel := context.WithTimeout(ctx, cfg.DatabaseConnect)
	defer cancel()

	connCtx = logger.AppendCtx(
		connCtx,
		slog.Any("function", "connecting to database"),
	)

	conn, err := postgres.New(connCtx, cfg, log)
	if err != nil {
		return nil, fmt.Errorf("create db connection: %w", err)
	}

	if err := checkSchemaVersion(connCtx, conn.GetConn()); err != nil {
		return nil, errors.Join(err, conn.Stop(connCtx))
	}

	return conn, nil
}

func checkSchemaVersion(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
},
) error {
	version, err := postgres.SchemaVersion(ctx, db)
	if err != nil {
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
