package app

import (
	"context"
	"log/slog"
	"time"

	"support_bot/internal/alert"
	"support_bot/internal/collector"
	"support_bot/internal/collector/appmetrica"
	"support_bot/internal/collector/grafana"
	"support_bot/internal/collector/httpcoll"
	"support_bot/internal/collector/jira"
	"support_bot/internal/collector/metabase"
	pgcoll "support_bot/internal/collector/postgres"
	"support_bot/internal/collector/prometheus"
	"support_bot/internal/collector/zabbix"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/delivery"
	maxadp "support_bot/internal/delivery/max"
	"support_bot/internal/delivery/telegram"
	eventcreator "support_bot/internal/event_creator"
	"support_bot/internal/export/browser"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/orchestrator"
	graph "support_bot/internal/pipeline"
	"support_bot/internal/postgres"
	"support_bot/internal/runlog"
	reportsvc "support_bot/internal/service"
	"support_bot/internal/sheduler"
	reportstore "support_bot/internal/store"
	"support_bot/internal/tg_bot/service"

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
	newSpecialEventChan,
	newShdAPIChan,
	newCronStore,
	fx.Annotate(
		newSheduler,
		fx.ParamTags(``, ``, ``, `name:"eventChan"`, ``),
	),
	fx.Annotate(newEventAPI, fx.ParamTags(`name:"eventChan"`, ``)),
	newScriptStore,
	newSentMsgStore,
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
			``,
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

// newSpecialEventChan создаёт канал специальных событий личного кабинета.
func newSpecialEventChan() chan models.SpecialEventForLK {
	return make(chan models.SpecialEventForLK, reportBufferSize)
}

// newShdAPIChan создаёт канал команд API планировщика.
func newShdAPIChan() chan sheduler.SheduleAPIEvent {
	return make(chan sheduler.SheduleAPIEvent, 5)
}

// newSheduler создаёт планировщик и регистрирует его остановку.
func newSheduler(
	appCtx context.Context,
	cronStore *reportstore.CronStore,
	log *slog.Logger,
	events chan models.Event,
	shdAPI chan sheduler.SheduleAPIEvent,
	lc fx.Lifecycle,
	location *time.Location,
) *sheduler.Sheduler {
	shd := sheduler.NewSheduler(
		cronStore,
		log,
		events,
		shdAPI,
		location,
	)

	ctx, cancel := context.WithCancel(appCtx)
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)

				shd.Run(ctx)
			}()

			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()

			select {
			case <-done:
				return nil
			case <-stop.Done():
				return stop.Err()
			}
		},
	})

	return shd
}

// newCronStore создаёт хранилище расписаний из основного пула PostgreSQL.
func newCronStore(rdb *postgres.DB) *reportstore.CronStore {
	return reportstore.NewCronStore(rdb.GetConn())
}

// newEventAPI связывает каналы событий с API запуска отчётов.
func newEventAPI(
	eventChan chan models.Event,
	specialEventChan chan models.SpecialEventForLK,
) *eventcreator.EventAPI {
	return eventcreator.NewEventAPI(eventChan, specialEventChan)
}

// newScriptStore создаёт хранилище Lua-скриптов из основного пула PostgreSQL.
func newScriptStore(rdb *postgres.DB) *reportstore.ScriptStore {
	return reportstore.NewScriptStore(rdb.GetConn())
}

// newSentMsgStore создаёт хранилище отправленных сообщений.
func newSentMsgStore(
	rdb *postgres.DB,
	log *slog.Logger,
) *reportstore.SentMsgStore {
	return reportstore.NewSentMsgStore(rdb.GetConn(), log)
}

// newRunStore создаёт хранилище истории запусков отчётов.
func newRunStore(rdb *postgres.DB) *reportstore.RunStore {
	return reportstore.NewRunStore(rdb.GetConn())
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

// newRunRecorder создаёт регистратор истории запусков и подключает его жизненный цикл.
func newRunRecorder(
	appCtx context.Context,
	store *reportstore.RunStore,
	alerter runlog.Alerter,
	alerts *alert.Processor,
	cfg *config.Config,
	log *slog.Logger,
	lc fx.Lifecycle,
) *runlog.Recorder {
	rec := runlog.New(store, alerter, alerts.Process, cfg.Runs, log)

	lc.Append(fx.Hook{OnStart: func(context.Context) error {
		rec.Start(appCtx)

		return nil
	}})

	return rec
}

// newDeleter создаёт обработчик удаления отправленных сообщений.
func newDeleter(
	appCtx context.Context,
	delChan chan models.Event,
	tg *telegram.ChatAdaptor,
	maxAdp *maxadp.Adaptor,
	delRepo *reportstore.SentMsgStore,
	alerter runlog.Alerter,
	log *slog.Logger,
	lc fx.Lifecycle,
) *orchestrator.Deleter {
	deleter := orchestrator.NewDeleter(
		delChan,
		tg,
		maxAdp,
		delRepo,
		alerter,
		log,
	)

	lc.Append(fx.Hook{OnStart: func(context.Context) error {
		deleter.Start(appCtx)

		return nil
	}})

	return deleter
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
	return graph.New(graph.Config{
		Workdir: cfg.Run.Workdir,
		DuckDB:  cfg.DuckDB,
		Browser: pool,
		Log:     log,
	}, map[string]collector.SourceFetcher{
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

// newGenerator создаёт генератор файлов и текста отчётов.
func newGenerator(
	appCtx context.Context,
	log *slog.Logger,
	lc fx.Lifecycle,
	runner *graph.Runner,
	sources *connection.Source,
	scripts *reportstore.ScriptStore,
) *generator.Generator {
	gen := generator.New(4, log, generator.Graph{
		Runner: runner, Connections: sources, Scripts: scripts,
	})

	lc.Append(fx.Hook{OnStart: func(context.Context) error {
		gen.Start(appCtx)

		return nil
	}})

	return gen
}

// newReportStore создаёт хранилище отчётов из основного пула PostgreSQL.
func newReportStore(
	rdb *postgres.DB,
	log *slog.Logger,
) *reportstore.ReportStore {
	return reportstore.NewReportStore(rdb.GetConn(), log)
}

// newOrchestrator связывает обработку событий, генерацию и доставку отчётов.
func newOrchestrator(
	appCtx context.Context,
	eventChan chan models.Event,
	specialEventChan chan models.SpecialEventForLK,
	delChan chan models.Event,
	orchRepo *reportstore.ReportStore,
	gen *generator.Generator,
	snd *delivery.Dispatcher,
	delRepo *reportstore.SentMsgStore,
	runs *runlog.Recorder,
	log *slog.Logger,
	lc fx.Lifecycle,
) *orchestrator.Orchestrator {
	orch := orchestrator.New(
		eventChan,
		specialEventChan,
		delChan,
		orchRepo,
		gen,
		snd,
		delRepo,
		runs,
		log,
	)

	lc.Append(fx.Hook{OnStart: func(context.Context) error {
		orch.Start(appCtx)

		return nil
	}})

	return orch
}

// newReportGenService создаёт сервис ручного запуска и генерации отчётов.
func newReportGenService(
	reportStore *reportstore.ReportStore,
	orch *orchestrator.Orchestrator,
	log *slog.Logger,
) *reportsvc.Report {
	return reportsvc.NewReport(reportStore, orch, log)
}
