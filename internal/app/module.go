// Package app собирает зависимости и жизненный цикл приложения.
package app

import (
	"context"

	apihttp "support_bot/internal/api/http"
	"support_bot/internal/metrics"
	"support_bot/internal/orchestrator"
	"support_bot/internal/runqueue"
	"support_bot/internal/sheduler"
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
	fx.Provide(newRunQueue, newRunExecutor),
	// fx's dependency graph is lazy — these components have no other
	// dependents, so force their construction here to register their
	// fx.Lifecycle hooks.
	fx.Invoke(func(
		*tgbot.Router,
		*apihttp.Server,
		*metrics.Server,
		*sheduler.Sheduler,
		*orchestrator.Deleter,
	) {
	}),
	// Останавливаем приём и дожидаемся исполнителя до остановки его зависимостей.
	fx.Invoke(func(
		lc fx.Lifecycle,
		cancel context.CancelFunc,
		executor *runqueue.Executor,
		scheduler *sheduler.Sheduler,
		orch *orchestrator.Orchestrator,
	) {
		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				err := executor.Start(ctx, orch.HandleQueuedRun, scheduler.Run)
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
