package app

import (
	"log/slog"

	"prism/internal/artifact"
	"prism/internal/config"
	"prism/internal/postgres"
	"prism/internal/runlog"
	"prism/internal/runqueue"
	"prism/internal/service"
	reportstore "prism/internal/store"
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

// newRunAdmission подключает HTTP и Telegram к одной очереди запусков.
func newRunAdmission(
	db *postgres.DB,
	queue *runqueue.Queue,
	executor *runqueue.Executor,
	snapshots reportstore.RunSnapshots,
	log *slog.Logger,
) *service.RunAdmission {
	return service.NewRunAdmission(
		db.GetConn(),
		queue,
		executor.Ready,
		snapshots,
		log,
	)
}

func newRunExecutor(
	cfg *config.Config,
	db *postgres.DB,
	queue *runqueue.Queue,
	artifacts *artifact.Store,
	clients *deliveryClients,
	log *slog.Logger,
) *runqueue.Executor {
	executor := runqueue.NewExecutor(
		queue,
		db.GetConn().Config().ConnConfig,
		cfg.Jobs.ShutdownTimeout,
		log,
	)
	executor.SetDeliveryStartup(clients.start)

	if artifacts != nil {
		executor.SetArtifactStorage(artifacts, cfg.Retention.Artifacts)
	}

	return executor
}
