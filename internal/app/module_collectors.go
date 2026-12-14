package app

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"support_bot/internal/collector"
	"support_bot/internal/collector/appmetrica"
	"support_bot/internal/collector/grafana"
	"support_bot/internal/collector/httpcoll"
	"support_bot/internal/collector/jira"
	"support_bot/internal/collector/metabase"
	"support_bot/internal/collector/postgres"
	"support_bot/internal/collector/prometheus"
	"support_bot/internal/collector/zabbix"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
	pgdb "support_bot/internal/postgres"
	"support_bot/internal/store"

	"go.uber.org/fx"
)

// Пределы ниже ограничивают одновременную работу источников данных.
const (
	// collectorsParallel ограничивает число параллельных операций сбора данных.
	collectorsParallel uint8 = collector.SourceParallelism
)

// collectorsModule регистрирует зависимости этого компонента в контейнере приложения.
var collectorsModule = fx.Module(
	"collectors",
	fx.Provide(
		newMetabase,
		newAppMetricaCollector,
		newJira,
		newPostgresCollector,
		newPrometheusCollector,
		newGrafanaAlertsCollector,
		newZabbixCollector,
		newCipher,
		newSecretStore,
		newHTTPCollector,
		newConnectionProvider,
		newCollector,
	),
)

func newConnectionProvider(
	ctx context.Context,
	cfg *config.Config,
	rdb *pgdb.DB,
	cipher *secret.Cipher,
	log *slog.Logger,
) (*connection.Source, error) {
	dbCtx, cancel := context.WithTimeout(ctx, cfg.Database.DatabaseConnect)
	defer cancel()

	return connection.NewProvider(
		dbCtx, cfg.ConnectionEntries(), sqlcgen.New(rdb.GetConn()), cipher, log,
	)
}

// newMetabase создаёт клиент Metabase по адресу из конфигурации.
func newMetabase(sources *connection.Source) *metabase.Metabase {
	return metabase.NewWithProvider(sources)
}

// newAppMetricaCollector создаёт коллектор AppMetrica и регистрирует его завершение.
func newAppMetricaCollector(
	ctx context.Context,
	sources *connection.Source,
	log *slog.Logger,
) *appmetrica.Collector {
	appM := appmetrica.NewWithProvider(sources, log)

	sup, err := appM.GetApplications(ctx)
	switch {
	case errors.Is(err, connection.ErrNotFound):
		return appM
	case err != nil:
		log.ErrorContext(
			ctx,
			"error getting available applications for app metrica collector",
			slog.Any("error", err),
		)

	default:
		log.InfoContext(
			ctx,
			"get available apps for collect data from app metrica",
			slog.Int("count", len(sup)),
		)
	}

	return appM
}

// newJira создаёт клиент Jira по настройкам приложения.
func newJira(sources *connection.Source) *jira.Collector {
	return jira.NewWithProvider(sources)
}

// newPostgresCollector создаёт коллектор PostgreSQL и регистрирует закрытие его соединений.
func newPostgresCollector(
	ctx context.Context,
	lc fx.Lifecycle,
	cfg *config.Config,
	sources *connection.Source,
	log *slog.Logger,
) (*postgres.Collector, error) {
	var warmNames []string

	if sources.Mode() == connection.ConfigMode {
		warmNames = slices.Sorted(maps.Keys(cfg.Databases))
	}

	pg, err := postgres.NewWithProvider(ctx, sources, warmNames, log)
	if err != nil {
		return nil, err
	}

	lc.Append(fx.Hook{OnStop: func(context.Context) error {
		pg.Close()

		return nil
	}})

	return pg, nil
}

// newPrometheusCollector создаёт коллектор Prometheus по настроенным источникам.
func newPrometheusCollector(
	sources *connection.Source,
	log *slog.Logger,
) *prometheus.Collector {
	return prometheus.NewWithProvider(sources, log)
}

// newGrafanaAlertsCollector создаёт коллектор предупреждений Grafana.
func newGrafanaAlertsCollector(
	sources *connection.Source,
	log *slog.Logger,
) *grafana.Collector {
	return grafana.NewWithProvider(sources, log)
}

// newZabbixCollector создаёт коллектор Zabbix по настроенным источникам.
func newZabbixCollector(
	sources *connection.Source,
	log *slog.Logger,
) *zabbix.Collector {
	return zabbix.NewWithProvider(sources, log)
}

// newCipher возвращает nil без SECRETS_KEY: секреты из БД тогда недоступны.
func newCipher(cfg *config.Config) (*secret.Cipher, error) {
	if cfg.Secrets.Key == "" {
		return nil, nil //nolint:nilnil // ключ не задан — не ошибка
	}

	return secret.NewCipher(cfg.Secrets.Key.Value())
}

// newSecretStore создаёт хранилище секретов с ключом шифрования приложения.
func newSecretStore(rdb *pgdb.DB, c *secret.Cipher) *store.SecretStore {
	return store.NewSecretStore(rdb.GetConn(), c)
}

// newHTTPCollector создаёт HTTP-коллектор с доступом к разрешённым секретам.
func newHTTPCollector(
	sources *connection.Source,
	secrets *store.SecretStore,
	log *slog.Logger,
) *httpcoll.Collector {
	return httpcoll.NewWithProvider(sources, secrets, log)
}

// newCollector объединяет источники данных в коллектор отчётов.
func newCollector(
	mb *metabase.Metabase,
	appM *appmetrica.Collector,
	jiraColl *jira.Collector,
	pg *postgres.Collector,
	prom *prometheus.Collector,
	alerts *grafana.Collector,
	zbx *zabbix.Collector,
	httpColl *httpcoll.Collector,
	log *slog.Logger,
) *collector.Collector {
	return collector.NewCollector(collectorsParallel, collector.Fetchers{
		models.CollectTypeMetabase:      collector.IgnoreQuery(mb),
		models.CollectTypeAppMetrica:    collector.IgnoreQuery(appM),
		models.CollectTypeJIRA:          collector.IgnoreQuery(jiraColl),
		models.CollectTypePostgres:      pg,
		models.CollectTypePrometheus:    prom,
		models.CollectTypeGrafanaAlerts: alerts,
		models.CollectTypeZabbix:        zbx,
		models.CollectTypeHTTP:          httpColl,
	}, log)
}
