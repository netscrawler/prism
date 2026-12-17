// Package app собирает зависимости и жизненный цикл приложения.
package app

import (
	"context"
	"log/slog"
	"sync"

	apihttp "support_bot/internal/api/http"
	"support_bot/internal/audit"
	"support_bot/internal/config"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/metrics"
	"support_bot/internal/orchestrator"
	"support_bot/internal/postgres"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/sheduler"
	"support_bot/internal/store"
	tgbot "support_bot/internal/tg_bot"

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
	fx.Provide(newArtifactStore, newRunQueue, newRunExecutor),
	// fx's dependency graph is lazy — these components have no other
	// dependents, so force their construction here to register their
	// fx.Lifecycle hooks.
	fx.Invoke(func(
		*tgbot.Router,
		*apihttp.Server,
		*metrics.Server,
		*sheduler.Sheduler,
	) {
	}),
	// Останавливаем приём и дожидаемся исполнителя до остановки его зависимостей.
	fx.Invoke(func(
		lc fx.Lifecycle,
		cancel context.CancelFunc,
		executor *runqueue.Executor,
		queue *runqueue.Queue,
		scheduler *sheduler.Sheduler,
		deleter *orchestrator.Deleter,
		orch *orchestrator.Orchestrator,
		snapshots store.RunSnapshots,
		db *postgres.DB,
		cfg *config.Config,
		log *slog.Logger,
	) {
		queries := sqlcgen.New(db.GetConn())
		queue.SetRunPreparer(orch.PrepareQueuedRun(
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
		))
		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				err := executor.Start(
					ctx,
					orch.HandleQueuedRun,
					func(ctx context.Context) {
						var workers sync.WaitGroup

						workers.Go(func() { deleter.Run(ctx) })
						workers.Go(func() {
							audit.RunRetention(
								ctx,
								queries,
								cfg.Retention.Audit,
								log,
							)
						})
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
	}),
)
