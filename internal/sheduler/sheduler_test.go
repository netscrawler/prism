package sheduler

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"prism/internal/metrics"
	"prism/internal/models"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCronRejectsNonStandardExpressions(t *testing.T) {
	t.Parallel()

	for _, expression := range []string{
		"0 0 0 * * *",
		"@daily",
		" CRON_TZ=Europe/Moscow 0 9 * * *",
		"TZ=UTC 0 9 * * *",
		"TZ=UTC",
	} {
		_, err := models.ParseCron(expression)
		assert.ErrorIs(t, err, models.ErrInvalidCron, expression)
	}
}

func TestCronSkipsMissingLocalTimeAndRunsTwiceInRepeatedHour(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	spring, err := models.ParseCron("30 2 * * *")
	require.NoError(t, err)

	beforeSpring := time.Date(2026, 3, 8, 0, 0, 0, 0, loc)
	assert.Equal(
		t,
		time.Date(2026, 3, 9, 6, 30, 0, 0, time.UTC),
		spring.Next(beforeSpring).UTC(),
	)

	boundary, err := models.ParseCron("0 3 * * *")
	require.NoError(t, err)
	assert.Equal(
		t,
		time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC),
		boundary.Next(beforeSpring).UTC(),
	)

	fall, err := models.ParseCron("30 1 * * *")
	require.NoError(t, err)

	beforeFall := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	first := fall.Next(beforeFall)
	assert.Equal(t, time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), first.UTC())
	assert.Equal(
		t,
		time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC),
		fall.Next(first).UTC(),
	)
}

func TestCronMidnightAfterHalfHourTransition(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("Australia/Lord_Howe")
	require.NoError(t, err)

	schedule, err := models.ParseCron("0 0 * * *")
	require.NoError(t, err)

	before := time.Date(2026, 4, 5, 0, 0, 0, 0, loc)
	want := time.Date(2026, 4, 5, 13, 30, 0, 0, time.UTC)
	require.Equal(t, want, schedule.Next(before).UTC())
}

func TestCronInLastDayOfFutureLeapYear(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	schedule, err := models.ParseCron("0 0 * * *")
	require.NoError(t, err)

	before := time.Date(2040, 12, 31, 0, 0, 0, 0, loc)
	want := time.Date(2041, 1, 1, 5, 0, 0, 0, time.UTC)
	require.Equal(t, want, schedule.Next(before).UTC())
}

func TestCronFindsLeapDayAfterNonLeapCentury(t *testing.T) {
	t.Parallel()

	schedule, err := models.ParseCron("0 0 29 2 *")
	require.NoError(t, err)

	before := time.Date(2096, 2, 29, 0, 0, 0, 0, time.UTC)
	want := time.Date(2104, 2, 29, 0, 0, 0, 0, time.UTC)
	require.Equal(t, want, schedule.Next(before))
}

func TestSchedulerReconcilesAfterLostNotificationAndKeepsManualPause(
	t *testing.T,
) {
	synctest.Test(t, func(t *testing.T) {
		f := newScheduleFixture(t, "0 9 * * *")

		// После рестарта глобальная applied уже сохранена, но локальное расписание пусто.
		require.True(t, f.scheduler.Ready())
		require.Equal(t, 1, f.store.snapshot().loads)
		require.Len(t, f.scheduler.cron.Entries(), 1)

		f.api.Stop()
		synctest.Wait()
		require.Zero(t, testutil.ToFloat64(metrics.SchedulerRunning))

		f.store.replace(true, "0 9 * * *", "0 10 * * *")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Equal(t, models.SchedulerStatus{
			DesiredRevision: 2, AppliedRevision: 2, State: "applied",
		}, f.store.snapshot().status)
		require.Len(t, f.scheduler.cron.Entries(), 2)
		require.Zero(t, testutil.ToFloat64(metrics.SchedulerRunning))

		f.store.notify <- struct{}{}

		synctest.Wait()
		require.Equal(t, 2, f.store.snapshot().loads)

		f.api.Start()
		f.api.Start()
		synctest.Wait()
		require.Len(t, f.scheduler.cron.Entries(), 2)
		require.Equal(t, 2, f.store.snapshot().loads)
		require.InDelta(t, 1, testutil.ToFloat64(metrics.SchedulerRunning), 0)
	})
}

func TestSchedulerRetriesFailureWithoutReplacingLastValidSchedule(
	t *testing.T,
) {
	synctest.Test(t, func(t *testing.T) {
		failures := metrics.SchedulerApplyErrors.WithLabelValues("invalid_cron")
		initialFailures := testutil.ToFloat64(failures)
		f := newScheduleFixture(t, "@daily")
		require.False(t, f.scheduler.Ready())
		require.Equal(t, "error", f.store.snapshot().status.State)
		require.Equal(t, "invalid_cron", f.store.snapshot().errorCode)
		require.InDelta(t, initialFailures+1, testutil.ToFloat64(failures), 0)

		f.store.replace(false, "0 9 * * *")

		start := time.Now()

		f.store.notify <- struct{}{}

		synctest.Wait()
		require.True(t, f.scheduler.Ready())
		require.Equal(t, "applied", f.store.snapshot().status.State)
		require.Zero(t, time.Since(start))

		lastGood := f.scheduler.cron

		f.store.replace(true, "@daily")

		f.store.notify <- struct{}{}

		synctest.Wait()
		require.Same(t, lastGood, f.scheduler.cron)
		require.Equal(t, models.SchedulerStatus{
			DesiredRevision: 2, AppliedRevision: 1, State: "error",
		}, f.store.snapshot().status)
		require.Equal(t, "invalid_cron", f.store.snapshot().errorCode)

		f.api.Stop()
		f.store.replace(false, "0 10 * * *")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.NotSame(t, lastGood, f.scheduler.cron)
		require.Equal(t, "applied", f.store.snapshot().status.State)
		require.Empty(t, f.store.snapshot().errorCode)
	})
}

func TestSchedulerTickOnlyDispatchesClaimedCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newScheduleFixture(t, "* * * * *")
		entry := f.scheduler.cron.Entries()[0]

		// В БД очистка уже выключена, но запись расписания ещё действует.
		f.store.setDisabled(true)

		time.Sleep(time.Until(entry.Next))
		synctest.Wait()
		require.Empty(t, f.events)
		require.Len(t, f.store.snapshot().attempts, 1)

		// Проверяем тот же тик после включения и повторной обработки.
		f.store.setDisabled(false)

		entry.Job.Run()
		entry.Job.Run()
		require.Len(t, f.events, 1)
		require.Equal(
			t,
			models.NewEvent("cleanup", int(models.EventTypeDeleteSentReport)),
			<-f.events,
		)
		require.Equal(
			t,
			[]time.Time{entry.Next.UTC(), entry.Next.UTC(), entry.Next.UTC()},
			f.store.snapshot().attempts,
		)
	})
}

func TestSchedulerDoesNotReplayTicksAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newScheduleFixture(t, "* * * * *")
		f.stop()
		time.Sleep(3 * time.Minute)
		f.store.replace(true, "*/2 * * * *")

		restarted := startSchedule(t, f.store)
		require.True(t, restarted.scheduler.Ready())
		require.Equal(t, int64(2), f.store.snapshot().status.AppliedRevision)
		require.Empty(t, f.store.snapshot().attempts)
		require.Empty(t, restarted.events)

		next := restarted.scheduler.cron.Entries()[0].Next
		time.Sleep(time.Until(next))
		synctest.Wait()
		require.Equal(t, []time.Time{next.UTC()}, f.store.snapshot().attempts)
		require.Len(t, restarted.events, 1)
	})
}

type scheduleFixture struct {
	scheduler *Sheduler
	store     *scheduleTestStore
	api       *SheduleAPI
	events    <-chan models.Event
	stop      func()
}

func newScheduleFixture(t *testing.T, expression string) scheduleFixture {
	t.Helper()

	store := &scheduleTestStore{
		state: scheduleTestState{
			status: models.SchedulerStatus{
				DesiredRevision: 1,
				AppliedRevision: 1,
				State:           "applied",
			},
		},
		notify: make(chan struct{}),
	}

	store.replace(false, expression)

	return startSchedule(t, store)
}

func startSchedule(t *testing.T, store *scheduleTestStore) scheduleFixture {
	t.Helper()

	commands := make(chan SheduleAPIEvent)
	events := make(chan models.Event, 5)
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	s := NewSheduler(
		store,
		slog.New(slog.DiscardHandler),
		events,
		commands,
		loc,
	)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		s.Run(ctx)
	}()

	synctest.Wait()

	stop := func() {
		cancel()
		<-done
		require.False(t, s.Ready())
		require.Zero(t, testutil.ToFloat64(metrics.SchedulerRunning))
	}
	t.Cleanup(stop)

	return scheduleFixture{
		scheduler: s,
		store:     store,
		api:       NewSheduleAPI(commands),
		events:    events,
		stop:      stop,
	}
}

type scheduleTestStore struct {
	mu     sync.Mutex
	state  scheduleTestState
	units  []models.SheduleUnit
	notify chan struct{}

	disabled bool
	claimed  time.Time
}

type scheduleTestState struct {
	attempts  []time.Time
	status    models.SchedulerStatus
	loads     int
	errorCode string
}

func (s *scheduleTestStore) snapshot() scheduleTestState {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.state

	state.attempts = slices.Clone(s.state.attempts)

	return state
}

func (s *scheduleTestStore) setDisabled(disabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.disabled = disabled
}

func (s *scheduleTestStore) replace(bump bool, expressions ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if bump {
		s.state.status.DesiredRevision++

		s.state.status.State = "pending"
	}

	s.units = make([]models.SheduleUnit, 0, len(expressions))
	for _, expression := range expressions {
		s.units = append(s.units, models.SheduleUnit{
			Name: "cleanup", Crontab: expression,
			EventType: int(models.EventTypeDeleteSentReport),
		})
	}
}

func (s *scheduleTestStore) LoadActive(
	context.Context,
) ([]models.SheduleUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.loads++

	return slices.Clone(s.units), nil
}

func (s *scheduleTestStore) LoadSchedulerRevision(
	context.Context,
) (int64, time.Time, error) {
	return s.snapshot().status.DesiredRevision, time.Now(), nil
}

func (s *scheduleTestStore) MarkSchedulerApplied(
	_ context.Context,
	revision int64,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if revision != s.state.status.DesiredRevision {
		return false, nil
	}

	s.state.status.AppliedRevision = revision
	s.state.status.State = "applied"
	s.state.errorCode = ""

	return true, nil
}

func (s *scheduleTestStore) MarkSchedulerError(
	_ context.Context,
	revision int64,
	code string,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if revision == s.state.status.DesiredRevision {
		s.state.status.State = "error"
		s.state.errorCode = code
	}

	return nil
}

func (s *scheduleTestStore) ListenScheduleChanges(
	ctx context.Context,
	changes chan<- struct{},
) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.notify:
			select {
			case changes <- struct{}{}:
			default:
			}
		}
	}
}

func (s *scheduleTestStore) ClaimScheduledTick(
	_ context.Context,
	unit models.SheduleUnit,
	revision int64,
	scheduledAt time.Time,
) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.attempts = append(s.state.attempts, scheduledAt)

	if s.disabled || s.claimed.Equal(scheduledAt) ||
		s.state.status.DesiredRevision != revision {
		return nil, nil
	}

	s.claimed = scheduledAt

	return []string{unit.Name}, nil
}

func TestSchedulerIgnoresLegacyImpossibleDate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newScheduleFixture(t, "0 9 * * *")
		f.store.replace(true, "0 9 * * *", "0 8 31 2 *")

		f.store.notify <- struct{}{}

		synctest.Wait()
		require.Equal(t, "applied", f.store.snapshot().status.State)
		require.Len(t, f.scheduler.cron.Entries(), 1)
	})
}
