package app

import (
	"log/slog"

	"support_bot/internal/artifact"
	"support_bot/internal/config"
	"support_bot/internal/postgres"
	"support_bot/internal/runlog"
	"support_bot/internal/runqueue"
)

func newArtifactStore(
	cfg *config.Config,
	db *postgres.DB,
) (*artifact.Store, error) {
	if cfg.Storage.Path == "" {
		return nil, nil //nolint:nilnil // Хранилище отключено.
	}

	store := artifact.NewStore(
		db.GetConn(),
		cfg.Storage.Path,
		cfg.Storage.MaxBytes,
	)
	if err := store.Prepare(); err != nil {
		return nil, err
	}

	return store, nil
}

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
	artifacts *artifact.Store,
	log *slog.Logger,
) *runqueue.Executor {
	executor := runqueue.NewExecutor(
		queue,
		db.GetConn().Config().ConnConfig,
		cfg.Jobs.ShutdownTimeout,
		log,
	)
	if artifacts != nil {
		executor.SetArtifactStorage(artifacts, cfg.Retention.Artifacts)
	}

	return executor
}
