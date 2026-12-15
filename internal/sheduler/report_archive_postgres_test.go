package sheduler

import (
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/store"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresOldTickAfterReportArchive(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	log := slog.New(slog.DiscardHandler)
	accountID, reportID := uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{
		AccountID: accountID, Role: auth.RoleEditor,
	})

	ctx = audit.WithActor(
		ctx,
		audit.Actor{
			ID:     accountID,
			Login:  "editor",
			Method: audit.MethodSession,
		},
	)

	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'editor', 'Editor', 'local', 'editor', 'unused')
	`, accountID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into reports (id, name, dsl, active)
		values ($1, 'scheduled', '{"schema_version":2,"name":"scheduled","active":true}', true)
	`, reportID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into crons (public_id, name, cron, is_active, event_type)
		values ($1, 'daily', '* * * * *', true, 0)
	`, uuid.New())
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into report_crons (report_id, cron_id)
		select $1, id from crons where name = 'daily'
	`, reportID)
	require.NoError(t, err)

	crons := store.NewCronStore(
		pool,
		runqueue.New(pool, 2, 100, time.Minute, time.Minute),
		store.RunSnapshots{},
	)
	applied, err := crons.MarkSchedulerApplied(ctx, 1)
	require.NoError(t, err)
	require.True(t, applied)

	events := make(chan models.Event, 2)
	scheduler := NewSheduler(crons, log, events, nil, time.UTC)
	unit := models.SheduleUnit{
		Name:      "daily",
		EventType: int(models.EventTypeGenReport),
	}
	now := time.Now().UTC()
	scheduler.tick(ctx, unit, 1, now)
	require.Empty(t, events)

	var queued int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from runs where state='queued'").
			Scan(&queued),
	)
	require.Equal(t, 1, queued)

	archived, err := service.NewReportWriter(pool, nil, log).
		Archive(ctx, reportID, 1)
	require.NoError(t, err)
	require.Equal(t, "pending", archived.SchedulerState)
	require.EqualValues(t, 1, archived.AppliedRevision)
	require.EqualValues(t, 2, archived.DesiredRevision)

	var cancelled int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from runs where state='cancelled'").
			Scan(&cancelled),
	)
	require.Equal(t, 1, cancelled)

	scheduler.tick(ctx, unit, 1, now.Add(time.Microsecond))
	require.Empty(t, events)
	scheduler.tick(ctx, unit, 2, now.Add(2*time.Microsecond))
	require.Empty(t, events)
}
