// Package app собирает зависимости и жизненный цикл приложения.
package app

import (
	"context"
	"sync"

	"prism/internal/alert"
	apihttp "prism/internal/api/http"
	"prism/internal/cleanup"
	"prism/internal/config"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery"
	"prism/internal/metrics"
	"prism/internal/orchestrator"
	"prism/internal/postgres"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/sheduler"
	"prism/internal/store"

	"go.uber.org/fx"
)

// Module регистрирует зависимости этого компонента в контейнере приложения.
var Module = fx.Options(
	storageModule,
	collectorsModule,
	deliveryModule,
	telegramModule,
	reportPipelineModule,
	httpModule,
	fx.Provide(
		newArtifactStore,
		newRunQueue,
		newRunExecutor,
		newRunAdmission,
		newCleanup,
	),
	// fx's dependency graph is lazy — these components have no other
	// dependents, so force their construction here to register their
	// fx.Lifecycle hooks.
	fx.Invoke(func(
		*metrics.Server,
		*sheduler.Sheduler,
	) {
	}),
	// Останавливаем приём и дожидаемся исполнителя до остановки его зависимостей.
	fx.Invoke(func(
		lc fx.Lifecycle,
		cancel context.CancelFunc,
		executor *runqueue.Executor,
		scheduler *sheduler.Sheduler,
		deleter *orchestrator.Deleter,
		orch *orchestrator.Orchestrator,
		snapshots store.RunSnapshots,
		db *postgres.DB,
		cleanups *cleanup.Scheduler,
		datasets *service.DatasetManager,
		dashboards *service.DashboardManager,
		dispatcher *delivery.Dispatcher,
		cfg *config.Config,
		notifications *alert.Processor,
		bots botServices,
		httpSrv *apihttp.Server,
	) {
		queries := sqlcgen.New(db.GetConn())

		datasets.ConfigureMonitoring(
			cfg.Storage.MaxBytes,
			notifications.Dataset,
		)

		bots.Forum.Current = func(ctx context.Context) bool { return executor.OwnsLease(ctx, queries) }

		var botJobs botWorkers

		executor.SetDeliveryStartup(func(ctx context.Context) error {
			var err error

			botJobs, err = bots.prepare(ctx, db.GetConn())

			return err
		}, func(ctx context.Context) {
			for i := range botJobs.discovery {
				botJobs.discovery[i].syncPending(ctx)
			}
		})

		prepare := orch.PrepareQueuedRun(
			func(ctx context.Context, q *sqlcgen.Queries, run sqlcgen.Run) (runqueue.PreparedRun, error) {
				return snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
			},
			func(ctx context.Context, run sqlcgen.Run, chatID *int64) error {
				err := service.AuthorizeRun(ctx, queries, run, chatID)
				if err != nil {
					return err
				}

				return runqueue.CheckLease(ctx, queries)
			},
		)
		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				err := executor.Start(
					ctx,
					prepare,
					func(ctx context.Context) {
						var workers sync.WaitGroup

						workers.Go(func() { botJobs.run(ctx) })
						workers.Go(func() { deleter.Run(ctx) })
						workers.Go(func() { cleanups.Run(ctx) })
						workers.Go(func() { datasets.RunDatasetSchedules(ctx) })
						workers.Go(
							func() { dashboards.RunDeliveries(ctx, dispatcher) },
						)
						workers.Go(
							func() { dashboards.RunPanelAlerts(ctx, notifications, cfg.Web.PublicOrigin) },
						)
						scheduler.Run(ctx)
						workers.Wait()
					},
				)
				if err != nil {
					cancel()
				}

				return err
			},
			OnStop: func(ctx context.Context) error {
				err := executor.Stop(ctx)

				cancel()

				return err
			},
		})
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error {
				httpSrv.Start()

				return nil
			},
			OnStop: httpSrv.Shutdown,
		})
	}),
)
