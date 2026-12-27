package app

import (
	"context"
	"log/slog"

	"prism/internal/artifact"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/cleanup"
	"prism/internal/config"
	"prism/internal/db/sqlcgen"
	"prism/internal/postgres"
	"prism/internal/store"
)

func newCleanup(
	cfg *config.Config,
	db *postgres.DB,
	artifacts *artifact.Store,
	journal *store.RunStore,
	sessions *auth.Sessions,
	log *slog.Logger,
) *cleanup.Scheduler {
	q := sqlcgen.New(db.GetConn())
	tasks := []cleanup.Task{
		{
			Kind:  cleanup.DraftConnections,
			Every: cleanup.LiveInterval,
			Run:   q.DeleteExpiredDraftConnections,
		},
		{
			Kind:  cleanup.Audit,
			Every: cleanup.Daily,
			Run: discardDeleted(func(ctx context.Context) (int64, error) {
				return audit.PurgeExpired(ctx, q, cfg.Retention.Audit)
			}),
		},
		{
			Kind:  cleanup.IdempotencyKeys,
			Every: cleanup.Daily,
			Run:   q.DeleteExpiredRunIdempotencyKeys,
		},
		{
			Kind:  cleanup.Runs,
			Every: cleanup.Daily,
			Run:   discardDeleted(journal.PurgeJournal),
		},
		{
			Kind:  cleanup.APITokens,
			Every: cleanup.Daily,
			Run:   discardDeleted(sessions.PurgeTokens),
		},
		{
			Kind:  cleanup.Sessions,
			Every: cleanup.Daily,
			Run:   discardDeleted(sessions.PurgeSessions),
		},
		{
			Kind:  cleanup.TelegramLinkCodes,
			Every: cleanup.Daily,
			Run:   discardDeleted(q.DeleteExpiredTelegramLinkCodes),
		},
		{
			Kind:  cleanup.TelegramLinkIssues,
			Every: cleanup.Daily,
			Run:   discardDeleted(q.DeleteStaleTelegramLinkIssues),
		},
	}

	cleanLive := q.DeleteExpiredLiveResults
	if artifacts != nil {
		cleanLive = discardDeleted(artifacts.CleanupLive)
		tasks = append(
			tasks,
			cleanup.Task{
				Kind:  cleanup.Artifacts,
				Every: cleanup.Hourly,
				Run:   discardDeleted(artifacts.Cleanup),
			},
			cleanup.Task{
				Kind:  cleanup.Dashboards,
				Every: cleanup.Daily,
				Run:   artifacts.CleanupDashboards,
			},
		)
	}

	tasks = append(
		tasks,
		cleanup.Task{
			Kind:  cleanup.LiveResults,
			Every: cleanup.LiveInterval,
			Run:   cleanLive,
		},
	)

	return cleanup.New(log, tasks...)
}

func discardDeleted(
	run func(context.Context) (int64, error),
) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := run(ctx)

		return err
	}
}
