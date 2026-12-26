package app

import (
	"context"
	"log/slog"
	"time"

	"prism/internal/alert"
	"prism/internal/artifact"
	"prism/internal/collector"
	"prism/internal/collector/appmetrica"
	"prism/internal/collector/grafana"
	"prism/internal/collector/httpcoll"
	"prism/internal/collector/jira"
	"prism/internal/collector/metabase"
	pgcoll "prism/internal/collector/postgres"
	"prism/internal/collector/prometheus"
	"prism/internal/collector/zabbix"
	"prism/internal/config"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery"
	"prism/internal/delivery/intent"
	maxadp "prism/internal/delivery/max"
	"prism/internal/delivery/telegram"
	"prism/internal/export/browser"
	"prism/internal/generator"
	"prism/internal/models"
	"prism/internal/orchestrator"
	graph "prism/internal/pipeline"
	"prism/internal/postgres"
	"prism/internal/runlog"
	"prism/internal/runqueue"
	reportsvc "prism/internal/service"
	"prism/internal/sheduler"
	reportstore "prism/internal/store"
	"prism/internal/tg_bot/service"

	"go.uber.org/fx"
)

// Размеры буферов ниже задают пропускную способность каналов обработки отчётов.
const (
	// reportBufferSize задаёт ёмкость каналов событий отчётов.
	reportBufferSize uint8 = 15
)

// reportPipelineModule регистрирует зависимости этого компонента в контейнере приложения.
var reportPipelineModule = fx.Module("report_pipeline", fx.Provide(
	(*config.Config).ReportLocation,
	fx.Annotate(newEventChan, fx.ResultTags(`name:"eventChan"`)),
	fx.Annotate(newDelChan, fx.ResultTags(`name:"delChan"`)),
	newShdAPIChan,
	newCronStore,
	newRunSnapshots,
	fx.Annotate(
		newSheduler,
		fx.ParamTags(``, ``, `name:"eventChan"`),
	),
	newScriptStore,
	newRunStore,
	newRunAlerter,
	newAlertProcessor,
	newRunRecorder,
	fx.Annotate(newDeleter, fx.ParamTags(``, `name:"delChan"`)),
	newBrowserPool,
	newGraphRunner,
	newGenerator,
	newReportStore,
	fx.Annotate(
		newOrchestrator,
		fx.ParamTags(
			``,
			`name:"eventChan"`,
			`name:"delChan"`,
			``,
			``,
			``,
			``,
			``,
		),
	),
	newReportGenService,
))

// newEventChan создаёт канал событий запуска отчётов.
func newEventChan() chan models.Event {
	return make(chan models.Event, reportBufferSize)
}

// newDelChan создаёт канал событий удаления отправленных сообщений.
func newDelChan() chan models.Event {
	return make(chan models.Event, reportBufferSize)
}

// newShdAPIChan создаёт канал команд API планировщика.
func newShdAPIChan() chan sheduler.SheduleAPIEvent {
	return make(chan sheduler.SheduleAPIEvent, 5)
}

// newSheduler создаёт планировщик, запускаемый владельцем блокировки очереди.
func newSheduler(
	cronStore *reportstore.CronStore,
	log *slog.Logger,
	events chan models.Event,
	shdAPI chan sheduler.SheduleAPIEvent,
	location *time.Location,
) *sheduler.Sheduler {
	return sheduler.NewSheduler(cronStore, log, events, shdAPI, location)
}

// newCronStore создаёт хранилище расписаний из основного пула PostgreSQL.
func newCronStore(
	rdb *postgres.DB,
	queue *runqueue.Queue,
	snapshots reportstore.RunSnapshots,
) *reportstore.CronStore {
	return reportstore.NewCronStore(rdb.GetConn(), queue, snapshots)
}

func newRunSnapshots(
	cfg *config.Config,
	connections *connection.Source,
	secrets *reportstore.SecretStore,
	location *time.Location,
) reportstore.RunSnapshots {
	return reportstore.RunSnapshots{
		Bots: intent.BotBindings{
			Telegram: cfg.TgBot.TelegramToken,
			Max:      cfg.MaxBot.Token,
		},
		Connections: connections,
		Secrets:     secrets,
		Location:    location,
	}
}

// newScriptStore создаёт хранилище Lua-скриптов из основного пула PostgreSQL.
func newScriptStore(rdb *postgres.DB) *reportstore.ScriptStore {
	return reportstore.NewScriptStore(rdb.GetConn())
}

// newRunStore создаёт хранилище истории запусков отчётов.
func newRunStore(rdb *postgres.DB, cfg *config.Config) *reportstore.RunStore {
	return reportstore.NewRunStore(rdb.GetConn(), cfg.Runs.Retention)
}

// newRunAlerter создаёт Telegram-оповещатель об ошибках запусков.
func newRunAlerter(
	cfg *config.Config,
	tg *telegram.ChatAdaptor,
	notify *service.Notify,
) runlog.Alerter {
	return runlog.NewTgAlerter(cfg.Alerts, tg, notify)
}

func newAlertProcessor(
	rdb *postgres.DB,
	dispatcher *delivery.Dispatcher,
	log *slog.Logger,
) *alert.Processor {
	return alert.New(rdb.GetConn(), dispatcher.SendAlert, log)
}

// newRunRecorder создаёт регистратор истории запусков.
func newRunRecorder(
	store *reportstore.RunStore,
	alerter runlog.Alerter,
	alerts *alert.Processor,
	log *slog.Logger,
) *runlog.Recorder {
	return runlog.New(store, alerter, alerts.Process, log)
}

// newDeleter создаёт обработчик удаления отправленных сообщений.
func newDeleter(
	rdb *postgres.DB,
	delChan chan models.Event,
	tg *telegram.ChatAdaptor,
	maxAdp *maxadp.Adaptor,
	alerter runlog.Alerter,
	location *time.Location,
	log *slog.Logger,
) *orchestrator.Deleter {
	return orchestrator.NewDeleter(
		rdb.GetConn(),
		delChan,
		tg,
		maxAdp,
		alerter,
		location,
		log,
	)
}

func newBrowserPool(
	cfg *config.Config,
	lc fx.Lifecycle,
) (*browser.Pool, error) {
	pool, err := browser.NewPool(cfg.Export.ChromiumPath, cfg.Jobs.Concurrency)
	if err != nil {
		return nil, err
	}

	lc.Append(fx.Hook{OnStop: func(context.Context) error {
		pool.Close()

		return nil
	}})

	return pool, nil
}

func newGraphRunner(
	cfg *config.Config,
	artifacts *artifact.Store,
	log *slog.Logger,
	pool *browser.Pool,
	mb *metabase.Metabase,
	appM *appmetrica.Collector,
	jiraColl *jira.Collector,
	pg *pgcoll.Collector,
	prom *prometheus.Collector,
	alerts *grafana.Collector,
	zbx *zabbix.Collector,
	httpColl *httpcoll.Collector,
) (*graph.Runner, error) {
	graphConfig := graph.Config{
		Workdir:           cfg.Run.Workdir,
		WorkspaceMaxBytes: cfg.Run.WorkspaceMaxBytes,
		DuckDB:            cfg.DuckDB,
		Browser:           pool,
		Log:               log,
	}
	if artifacts != nil {
		graphConfig.Workdir = artifacts.Workdir()
		graphConfig.DedicatedWorkdir = true
	}

	return graph.New(graphConfig, map[string]collector.SourceFetcher{
		"src.metabase":       mb,
		"src.appmetrica":     appM,
		"src.jira":           jiraColl,
		"src.postgres":       pg,
		"src.prometheus":     prom,
		"src.grafana_alerts": alerts,
		"src.zabbix":         zbx,
		"src.http":           httpColl,
	})
}

// newGenerator создаёт исполнитель графа для слота долговечной очереди.
func newGenerator(
	runner *graph.Runner,
	sources *connection.Source,
	scripts *reportstore.ScriptStore,
) *generator.Generator {
	return &generator.Generator{
		Runner: runner, Connections: sources, Scripts: scripts,
	}
}

// newReportStore создаёт хранилище отчётов из основного пула PostgreSQL.
func newReportStore(rdb *postgres.DB) *reportstore.ReportStore {
	return reportstore.NewReportStore(rdb.GetConn())
}

// newOrchestrator связывает обработку событий, генерацию и доставку отчётов.
func newOrchestrator(
	appCtx context.Context,
	eventChan chan models.Event,
	delChan chan models.Event,
	gen *generator.Generator,
	snd *delivery.Dispatcher,
	runs *runlog.Recorder,
	log *slog.Logger,
	lc fx.Lifecycle,
	cfg *config.Config,
	artifacts *artifact.Store,
	rdb *postgres.DB,
) *orchestrator.Orchestrator {
	orch := orchestrator.New(
		eventChan,
		delChan,
		gen,
		snd,
		runs,
		log,
	)
	orch.SetDeliveryJournal(sqlcgen.New(rdb.GetConn()))
	orch.SetArtifactStorage(
		artifacts,
		cfg.Retention.Artifacts,
		cfg.Run.MaxResultBytes,
	)

	lc.Append(fx.Hook{OnStart: func(context.Context) error {
		orch.Start(appCtx)

		return nil
	}})

	return orch
}

// newReportGenService создаёт сервис ручного запуска и генерации отчётов.
func newReportGenService(
	pool *postgres.DB,
	orch *orchestrator.Orchestrator,
	executor *runqueue.Executor,
	artifacts *artifact.Store,
) *reportsvc.Report {
	return reportsvc.NewReport(
		pool.GetConn(),
		artifacts,
		func(ctx context.Context, report models.Report, admit runqueue.PublicAdmission) (models.Data, error) {
			return orch.GeneratePublic(ctx, executor, report, admit)
		},
	)
}
