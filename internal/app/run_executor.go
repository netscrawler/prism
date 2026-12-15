package app

import (
	"log/slog"

	"support_bot/internal/config"
	"support_bot/internal/postgres"
	"support_bot/internal/runlog"
	"support_bot/internal/runqueue"
)

func newRunQueue(
	cfg *config.Config,
	db *postgres.DB,
	recorder *runlog.Recorder,
) *runqueue.Queue {
	jobs := cfg.Jobs

	queue := runqueue.New(
		db.GetConn(),
		jobs.Concurrency,
		jobs.QueueSize,
		jobs.RunTimeout,
		jobs.QueueTimeout,
	)
	queue.SetSystemRunReporter(recorder.Finished)

	return queue
}

func newRunExecutor(
	cfg *config.Config,
	db *postgres.DB,
	queue *runqueue.Queue,
	log *slog.Logger,
) *runqueue.Executor {
	return runqueue.NewExecutor(
		queue,
		db.GetConn().Config().ConnConfig,
		cfg.Jobs.ShutdownTimeout,
		log,
	)
}
