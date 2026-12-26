package alert

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"prism/internal/auth"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/runlog"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestPostgresAlertRulesScopeAndCooldown(t *testing.T) {
	pool, reportID, recipientID := alertFixture(t)
	ctx := t.Context()
	groupID := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into access_groups (id, name, name_norm) values ($1, 'Ops', 'ops')",
		groupID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into report_alert_groups values ($1, $2)",
		reportID,
		groupID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into alert_rules (id, name, scope_kind, scope_ids, events, recipient_id)
		values ($1, 'group', 'groups', array[$2::uuid], array['failed', 'recovered'], $3),
		       ($4, 'report', 'reports', array[$5::uuid], array['interrupted'], $3),
		       ($6, 'all', 'all', array[]::uuid[], array['partial'], $3)
	`, uuid.New(), groupID, recipientID, uuid.New(), reportID, uuid.New())
	require.NoError(t, err)
	assignTestRules(t, pool)

	_, err = pool.Exec(
		ctx,
		"update alert_rules set enabled = false where name = 'all'",
	)
	require.NoError(t, err)

	type sentAlert struct {
		text      string
		recipient models.Recipient
	}

	failedMetric := metrics.AlertsFailed.WithLabelValues("interrupted")
	failures := testutil.ToFloat64(failedMetric)
	suppressedMetric := metrics.AlertsSuppressed.WithLabelValues("failed")
	suppressed := testutil.ToFloat64(suppressedMetric)
	sent := make(chan sentAlert, 8)
	log := slog.New(slog.DiscardHandler)
	clock := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)

	p := New(
		pool,
		func(_ context.Context, recipient models.Recipient, text string) error {
			sent <- sentAlert{text: text, recipient: recipient}

			if strings.Contains(text, "interrupted") {
				return errors.New("delivery unavailable")
			}

			return nil
		},
		log,
	)

	p.now = func() time.Time { return clock }

	run := models.Run{
		ReportID:   reportID,
		ReportName: "orders",
		Kind:       models.RunKindCron,
		Error:      "private report data",
	}
	process := func(kind models.RunKind, status models.RunStatus, expected bool) {
		run.Kind, run.Status, run.FinishedAt = kind, status, clock

		matched, processErr := p.Process(ctx, run)
		require.NoError(t, processErr)
		require.Equal(t, expected, matched, status)
	}
	next := func(event string) sentAlert {
		select {
		case item := <-sent:
			require.Contains(t, item.text, "Событие: "+event)

			return item

		case <-time.After(5 * time.Second):
			t.Fatal("правило не отправило уведомление")

			return sentAlert{}
		}
	}

	process(models.RunKindTest, models.RunStatusFailed, false)
	process("preview", models.RunStatusFailed, false)
	process(models.RunKindCron, models.RunStatusSuccess, false)
	process(models.RunKindCron, models.RunStatusFailed, true)

	first := next("failed")
	require.Contains(t, first.text, "orders (Заказы)")
	require.Contains(t, first.text, "2026-12-15T08:00:00Z")
	require.Contains(t, first.text, "run_failed")
	require.NotContains(t, first.text, run.Error)
	require.Equal(
		t,
		models.RecipientType(models.EmailRecipient),
		first.recipient.Type,
	)
	require.Equal(t, []string{"ops@example.test"}, first.recipient.Email.Dest)

	clock = clock.Add(5 * time.Minute)

	process(models.RunKindCron, models.RunStatusFailed, true)
	require.InDelta(
		t,
		suppressed+1,
		testutil.ToFloat64(suppressedMetric),
		0.001,
	)

	repo := store.NewRunStore(pool, 0)
	fallback := new(rejectFallback)
	rec := runlog.New(repo, fallback, p.Process, log)

	saveRun := func(run models.Run) uuid.UUID {
		id := uuid.New()
		_, insertErr := pool.Exec(ctx, `
			insert into runs (
				id, kind, state, report_id, report_name, created_at, started_at,
				finished_at, error_code, error_message, skip_reason
			)
			values ($1, $2, $3, $4, $5, $6, $6, $7, nullif($8, ''), nullif($9, ''), nullif($10, ''))
		`, id, run.Kind, run.Status, reportID, run.ReportName, run.StartedAt,
			run.FinishedAt, run.ErrorCode, run.Error, run.Reason)
		require.NoError(t, insertErr)

		return id
	}

	saveRun(models.Run{
		ReportName: run.ReportName,
		Kind:       models.RunKindCron,
		Status:     models.RunStatusSuccess,
		StartedAt:  clock.Add(-2 * time.Minute),
		FinishedAt: clock.Add(-time.Minute),
	})

	run.StartedAt = clock.Add(-5 * time.Minute)
	run.ErrorCode = "run_failed"
	saveRun(run)

	run.Status, run.FinishedAt = models.RunStatusSkipped, clock.Add(time.Second)
	run.ErrorCode, run.Error, run.Reason = "", "", "evaluate"
	run.ID = saveRun(run)

	status, found, err := repo.PreviousStatus(ctx, run.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, models.RunStatusFailed, status)

	rec.Finished(ctx, run)
	require.False(t, fallback.called)
	require.Empty(t, sent)

	process(models.RunKindManual, models.RunStatusSuccess, true)
	next(recovered)
	process(models.RunKindCron, models.RunStatusSuccess, false)

	_, err = pool.Exec(
		ctx,
		"update reports set name='renamed' where id=$1",
		reportID,
	)
	require.NoError(t, err)

	run.Kind, run.Status = models.RunKindCron, models.RunStatusInterrupted
	run.StartedAt = clock.Add(time.Second)
	run.FinishedAt = clock.Add(2 * time.Second)
	run.ErrorCode, run.Error, run.Reason = "process_interrupted", "Execution interrupted.", ""
	run.ID = saveRun(run)
	rec.Finished(ctx, run)
	next("interrupted")
	require.Eventually(t, func() bool {
		return testutil.ToFloat64(failedMetric) == failures+1
	}, time.Second, time.Millisecond)

	admin := uuid.New()

	_, err = pool.Exec(
		ctx,
		"insert into accounts(id,login,role,source) values ($1,'operator','admin','local')",
		admin,
	)
	require.NoError(t, err)

	reader := auth.WithPrincipal(
		ctx,
		auth.Principal{AccountID: admin, Role: auth.RoleAdmin},
	)
	recorded, err := repo.List(reader, "renamed", 1)
	require.NoError(t, err)
	require.Len(t, recorded, 1)
	require.Equal(t, run.ID, recorded[0].ID)
	require.Equal(t, models.RunStatusInterrupted, recorded[0].Status)
	require.False(t, fallback.called)

	clock = clock.Add(10 * time.Minute)

	process(models.RunKindCron, models.RunStatusSuccess, true)
	next(recovered)
	process(models.RunKindCron, models.RunStatusFailed, true)
	next("failed")
	process(models.RunKindCron, models.RunStatusPartial, false)

	_, err = pool.Exec(
		ctx,
		"insert into reports (id, name, dsl) values ($1, 'outside', '{}')",
		uuid.New(),
	)
	require.NoError(t, err)

	run.ReportName = "outside"
	run.ReportID = uuid.Nil

	process(models.RunKindCron, models.RunStatusInterrupted, false)
	process(models.RunKindCron, models.RunStatusFailed, false)
}

func TestPostgresAlertRulesSerializeConcurrentTransitions(t *testing.T) {
	pool, _, recipientID := alertFixture(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		insert into alert_rules (id, name, scope_kind, events, recipient_id)
		values ($1, 'global', 'all', array['failed', 'recovered'], $2)
	`, uuid.New(), recipientID)
	require.NoError(t, err)
	assignTestRules(t, pool)

	events := make(chan string, 4)
	p := New(
		pool,
		func(_ context.Context, _ models.Recipient, text string) error {
			events <- text

			return nil
		},
		slog.New(slog.DiscardHandler),
	)

	runConcurrently := func(status models.RunStatus) int {
		t.Helper()

		type result struct {
			matched bool
			err     error
		}

		start := make(chan struct{})
		done := make(chan result, 2)

		for range 2 {
			go func() {
				<-start

				matched, err := p.Process(ctx, models.Run{
					ReportName: "orders",
					Kind:       models.RunKindCron,
					Status:     status,
				})
				done <- result{matched: matched, err: err}
			}()
		}

		close(start)

		var matches int

		for range 2 {
			value := <-done
			require.NoError(t, value.err)

			if value.matched {
				matches++
			}
		}

		return matches
	}

	metric := metrics.AlertsSuppressed.WithLabelValues("failed")
	before := testutil.ToFloat64(metric)

	require.Equal(t, 2, runConcurrently(models.RunStatusFailed))
	require.InDelta(t, before+1, testutil.ToFloat64(metric), 0.001)
	require.Equal(t, 1, runConcurrently(models.RunStatusSuccess))

	msgs := make([]string, 0, 2)
	for range 2 {
		select {
		case msg := <-events:
			msgs = append(msgs, msg)
		case <-time.After(5 * time.Second):
			t.Fatal("правило не отправило уведомление")
		}
	}

	allMsgs := strings.Join(msgs, "\n")
	require.Contains(t, allMsgs, "Событие: failed")
	require.Contains(t, allMsgs, "Событие: recovered")

	var reserved int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from alert_state").Scan(&reserved),
	)
	require.Equal(t, 1, reserved)
}

func TestAlertDeliveryDeadlineAndSafeFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer

		metric := metrics.AlertsFailed.WithLabelValues("failed")
		before := testutil.ToFloat64(metric)
		p := New(
			nil,
			func(ctx context.Context, _ models.Recipient, _ string) error {
				<-ctx.Done()

				return errors.Join(
					ctx.Err(),
					errors.New("ops@example.test private report data"),
				)
			},
			slog.New(slog.NewTextHandler(&out, nil)),
		)
		started := time.Now()

		p.deliver(t.Context(), models.Recipient{}, "unsafe detail", "failed")

		require.Equal(t, 30*time.Second, time.Since(started))
		require.InDelta(t, before+1, testutil.ToFloat64(metric), 0.001)
		require.Contains(t, out.String(), "reason=timeout")
		require.NotContains(t, out.String(), "ops@example.test")
		require.NotContains(t, out.String(), "private report data")
		require.NotContains(t, out.String(), "unsafe detail")
	})
}

type rejectFallback struct{ called bool }

func (f *rejectFallback) Alert(context.Context, string) error {
	f.called = true

	return nil
}

func alertFixture(t *testing.T) (*pgxpool.Pool, uuid.UUID, int32) {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	reportID := uuid.New()

	_, err := pool.Exec(ctx, `
		insert into reports (id, name, dsl)
		values ($1, 'orders', '{"title": "Заказы"}')
	`, reportID)
	require.NoError(t, err)

	var recipientID int32

	err = pool.QueryRow(ctx, `
		with template as (
			insert into email_templates (dest, subject)
			values (array['ops@example.test'], 'Template')
			returning id
		)
		insert into recipients (public_id, name, type, email_id)
		select $1, 'ops', 'email', id from template
		returning id
	`, uuid.New()).Scan(&recipientID)
	require.NoError(t, err)

	return pool, reportID, recipientID
}

func assignTestRules(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	_, err := pool.Exec(t.Context(), `with owner as (
 insert into accounts(id,login,role,source) values ($1,'rules','admin','local') returning id)
 update delivery_access set owner_id=(select id from owner) where resource='alert_rule'`, uuid.New())
	require.NoError(t, err)
}

func TestG12AlertGroupOwner(t *testing.T) {
	pool, report, recipient := alertFixture(t)
	ctx := t.Context()
	owner, group := uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into accounts(id,login,role,source,permissions) values ($1,'rules','editor','local',array['manage_delivery'])",
		owner,
	)
	exec(
		"insert into access_groups(id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	exec("insert into report_alert_groups values ($1,$2)", report, group)
	exec(
		"insert into alert_rules(id,name,scope_kind,scope_ids,events,recipient_id) values ($1,'group','groups',array[$2::uuid],array['failed'],$3)",
		uuid.New(),
		group,
		recipient,
	)

	p := New(pool, nil, slog.New(slog.DiscardHandler))
	check := func(count int) {
		t.Helper()

		plan, err := p.prepare(
			ctx,
			models.Run{
				ReportID:   report,
				ReportName: "orders",
				Kind:       models.RunKindCron,
				Status:     models.RunStatusFailed,
				FinishedAt: time.Now(),
			},
		)
		require.NoError(t, err)
		require.True(t, plan.matched)
		require.Len(t, plan.recipients, count)
	}
	check(0)
	exec("update delivery_access set owner_id=$1", owner)
	check(0)
	exec("update reports set everyone_mask=5 where id=$1", report)
	exec(
		"update accounts set source='ldap',ad_checked_at=now()-interval '24 hours 1 minute' where id=$1",
		owner,
	)
	check(0)
	exec("update accounts set ad_checked_at=now() where id=$1", owner)
	check(1)
}
