package runlog

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStore хранит тестовую историю запусков и имитирует ошибки хранилища.
type fakeStore struct {
	// mu защищает тестовые данные от одновременного доступа.
	mu sync.Mutex
	// runs содержит тестовые записи запусков.
	runs []models.Run
	// lastCalls считает чтения предыдущего статуса.
	lastCalls int
	// hash содержит хеш предыдущего успешного запуска.
	hash string
	// hashErr задаёт ошибку чтения хеша.
	hashErr error
}

// PreviousStatus возвращает статус предыдущего тестового запуска.
func (s *fakeStore) PreviousStatus(
	_ context.Context,
	id uuid.UUID,
) (models.RunStatus, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.lastCalls++

	current := slices.IndexFunc(
		s.runs,
		func(run models.Run) bool { return run.ID == id },
	)

	if current < 0 {
		return "", false, nil
	}

	for _, r := range slices.Backward(s.runs[:current]) {
		if r.ReportName == s.runs[current].ReportName &&
			(r.Kind == models.RunKindCron || r.Kind == models.RunKindManual) &&
			r.Status != models.RunStatusCancelled &&
			(r.Status != models.RunStatusSkipped || r.Reason != models.RunReasonDuplicate) {
			return r.Status, true, nil
		}
	}

	return "", false, nil
}

// LastSuccessHash возвращает тестовый хеш предыдущего успешного запуска.
func (s *fakeStore) LastSuccessHash(
	_ context.Context,
	_ string,
) (string, bool, error) {
	return s.hash, s.hash != "", s.hashErr
}

// fakeAlerter запоминает отправленные уведомления в тестах.
type fakeAlerter struct {
	// mu защищает тестовые данные от одновременного доступа.
	mu sync.Mutex
	// texts содержит отправленные тестовые уведомления.
	texts []string
}

// Alert отправляет уведомление в чат, а при отсутствии чата администраторам.
func (a *fakeAlerter) Alert(_ context.Context, text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.texts = append(a.texts, text)

	return nil
}

type recorderFixture struct {
	*Recorder

	store *fakeStore
}

func (f *recorderFixture) finish(ctx context.Context, run models.Run) {
	run.ID = uuid.New()

	f.store.mu.Lock()

	f.store.runs = append(f.store.runs, run)
	f.store.mu.Unlock()

	f.Finished(ctx, run)
}

// setup создаёт регистратор запусков и заглушки для теста.
func setup() (*recorderFixture, *fakeStore, *fakeAlerter) {
	st, al := &fakeStore{}, &fakeAlerter{}

	recorder := New(st, al, nil, slog.New(slog.DiscardHandler))

	return &recorderFixture{Recorder: recorder, store: st}, st, al
}

// run создаёт тестовую запись запуска с заданным статусом.
func run(
	kind models.RunKind,
	status models.RunStatus,
	errText string,
) models.Run {
	return models.Run{
		ReportName: "r1",
		Kind:       kind,
		Status:     status,
		Error:      errText,
	}
}

// TestLastSuccessHash проверяет возврат хеша последнего успешного запуска и обработку ошибки хранилища.
func TestLastSuccessHash(t *testing.T) {
	r, st, _ := setup()

	st.hash = "h"

	h, ok, err := r.LastSuccessHash(t.Context(), "r1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "h", h)

	st.hashErr = errors.New("db down")
	_, _, err = r.LastSuccessHash(t.Context(), "r1")
	assert.ErrorIs(t, err, st.hashErr)
}

// TestFirstFailureAlerts проверяет уведомление при первом сбое отчёта.
func TestFirstFailureAlerts(t *testing.T) {
	r, _, al := setup()
	r.finish(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "boom"),
	)
	require.Len(t, al.texts, 1)
	assert.Contains(t, al.texts[0], "<b>r1</b> (cron): failed")
	assert.Contains(t, al.texts[0], "<pre>boom</pre>")
}

// TestRepeatedFailureSilent проверяет отсутствие повторного уведомления при продолжающемся сбое.
func TestRepeatedFailureSilent(t *testing.T) {
	r, _, al := setup()
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "a"))
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "b"))
	assert.Len(t, al.texts, 1)
}

// TestRecovery проверяет уведомление после восстановления отчёта.
func TestRecovery(t *testing.T) {
	r, _, al := setup()
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "a"))
	r.finish(
		t.Context(),
		run(models.RunKindCron, models.RunStatusCancelled, "отчёт недоступен"),
	)
	require.Len(t, al.texts, 1)

	r.finish(
		t.Context(),
		run(models.RunKindManual, models.RunStatusSuccess, ""),
	)
	require.Len(t, al.texts, 2)
	assert.Contains(t, al.texts[1], "снова работает")
	assert.Contains(t, al.texts[1], "(manual)")
}

// TestTestAndTelegramIgnored проверяет, что пробные запуски и запуски ЛК не меняют состояние уведомлений.
func TestTestAndTelegramIgnored(t *testing.T) {
	r, st, al := setup()
	r.finish(t.Context(), run(models.RunKindTest, models.RunStatusFailed, "a"))
	r.finish(
		t.Context(),
		run(models.RunKindTelegram, models.RunStatusFailed, "a"),
	)
	assert.Empty(t, al.texts)
	assert.Zero(t, st.lastCalls)
	assert.Len(t, st.runs, 2)
}

// TestTelegramDoesNotMuteCronFailure проверяет, что запуск ЛК не скрывает сбой запуска по расписанию.
func TestTelegramDoesNotMuteCronFailure(t *testing.T) {
	r, _, al := setup()
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusSuccess, ""))
	r.finish(
		t.Context(),
		run(models.RunKindTelegram, models.RunStatusFailed, "x"),
	)
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "y"))
	require.Len(t, al.texts, 1)
	assert.Contains(t, al.texts[0], "y")
}

func TestRuleMatchSuppressesFallbackAfterRecording(t *testing.T) {
	r, st, al := setup()

	var applied []models.RunStatus

	r.processRules = func(_ context.Context, completed models.Run) (bool, error) {
		require.Equal(t, completed, st.runs[len(st.runs)-1])

		applied = append(applied, completed.Status)

		return completed.Status != models.RunStatusInterrupted, nil
	}

	ctx := t.Context()
	r.finish(ctx, run(models.RunKindTest, models.RunStatusFailed, "test"))
	r.finish(ctx, run("preview", models.RunStatusFailed, "preview"))
	r.finish(ctx, run(models.RunKindCron, models.RunStatusPartial, "partial"))
	r.finish(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	require.Empty(t, al.texts)

	r.finish(
		ctx,
		run(models.RunKindManual, models.RunStatusInterrupted, "interrupted"),
	)
	require.Len(t, al.texts, 1)
	require.Contains(t, al.texts[0], "interrupted")
	require.Equal(t, []models.RunStatus{
		models.RunStatusPartial,
		models.RunStatusSuccess,
		models.RunStatusInterrupted,
	}, applied)
}

func TestRuleCheckErrorSuppressesFallback(t *testing.T) {
	r, st, al := setup()

	var log bytes.Buffer

	r.log = slog.New(slog.NewTextHandler(&log, nil))
	r.processRules = func(context.Context, models.Run) (bool, error) {
		return false, errors.New("private report details")
	}

	r.finish(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "boom"),
	)
	require.Len(t, st.runs, 1)
	require.Empty(t, al.texts)
	require.Contains(t, log.String(), "reason=other")
	require.NotContains(t, log.String(), "private report details")
}

func TestOrdinarySkippedKeepsFallbackWithoutMatchingRule(t *testing.T) {
	r, _, al := setup()

	r.processRules = func(context.Context, models.Run) (bool, error) { return false, nil }

	r.finish(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "boom"),
	)
	r.finish(t.Context(), run(models.RunKindCron, models.RunStatusSkipped, ""))
	require.Len(t, al.texts, 2)
	require.Contains(t, al.texts[1], "снова работает")
}

func TestProductionNotificationsSerializeUntilRulesAreChecked(t *testing.T) {
	r, st, _ := setup()
	failureChecking := make(chan struct{})
	releaseFailure := make(chan struct{})
	successChecking := make(chan struct{}, 1)

	r.processRules = func(_ context.Context, completed models.Run) (bool, error) {
		if completed.Status == models.RunStatusFailed {
			close(failureChecking)
			<-releaseFailure
		} else {
			successChecking <- struct{}{}
		}

		return true, nil
	}

	ctx := t.Context()
	failedDone := make(chan struct{})

	go func() {
		defer close(failedDone)

		r.finish(ctx, run(models.RunKindCron, models.RunStatusFailed, "boom"))
	}()

	<-failureChecking

	successStarted, successDone := make(chan struct{}), make(chan struct{})

	go func() {
		close(successStarted)
		defer close(successDone)

		r.finish(ctx, run(models.RunKindManual, models.RunStatusSuccess, ""))
	}()

	<-successStarted

	select {
	case <-successChecking:
		t.Error("success reached rule checking before failed completed it")
	case <-time.After(40 * time.Millisecond):
	}

	st.mu.Lock()

	previousReadCalls := st.lastCalls
	st.mu.Unlock()
	close(releaseFailure)
	<-failedDone
	<-successDone
	require.Equal(
		t,
		1,
		previousReadCalls,
		"success read previous status before failure completed rule checking",
	)
	require.Equal(t, []models.RunStatus{
		models.RunStatusFailed, models.RunStatusSuccess,
	}, []models.RunStatus{st.runs[0].Status, st.runs[1].Status})
}

// TestErrorEscapedAndTruncated проверяет экранирование HTML и ограничение длины ошибки в уведомлении.
func TestErrorEscapedAndTruncated(t *testing.T) {
	r, _, al := setup()
	r.finish(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "<script>"),
	)
	assert.Contains(t, al.texts[0], "&lt;script&gt;")
	assert.NotContains(t, al.texts[0], "<script>")

	r2, _, al2 := setup()
	r2.finish(
		t.Context(),
		run(
			models.RunKindCron,
			models.RunStatusFailed,
			strings.Repeat("я", 600),
		),
	)
	assert.Contains(t, al2.texts[0], "<pre>"+strings.Repeat("я", 500)+"…</pre>")
}

// fakeTG запоминает текст уведомления, отправленного в тестовый чат.
type fakeTG struct {
	// chat содержит тестовый чат уведомления.
	chat models.TgChat
	// text содержит последний текст тестового уведомления.
	text string
}

// SendText запоминает текст тестового уведомления.
func (f *fakeTG) SendText(
	_ context.Context,
	c models.TgChat,
	s string,
) (*models.SentMessage, error) {
	f.chat, f.text = c, s

	return &models.SentMessage{}, nil
}

// fakeAdmins запоминает уведомление, разосланное тестовым администраторам.
type fakeAdmins struct {
	// text содержит последний текст тестового уведомления.
	text string
}

// SendAdminNotify запоминает текст уведомления для тестового администратора.
func (f *fakeAdmins) SendAdminNotify(_ context.Context, m string) { f.text = m }

// TestTgAlerter проверяет доставку уведомлений в настроенный чат или администраторам.
func TestTgAlerter(t *testing.T) {
	tg, ad := &fakeTG{}, &fakeAdmins{}
	require.NoError(
		t,
		NewTgAlerter(
			AlertsConfig{ChatID: 5, ThreadID: 7},
			tg,
			ad,
		).Alert(t.Context(), "x"),
	)
	assert.Equal(t, models.TgChat{ChatID: 5, ThreadID: 7}, tg.chat)
	assert.Empty(t, ad.text)

	tg, ad = &fakeTG{}, &fakeAdmins{}
	require.NoError(
		t,
		NewTgAlerter(AlertsConfig{}, tg, ad).Alert(t.Context(), "y"),
	)
	assert.Equal(t, "y", ad.text)
	assert.Empty(t, tg.text)
}

// TestFinishedCountsRun проверяет метки после записи результата запуска.
func TestFinishedCountsRun(t *testing.T) {
	r, _, _ := setup()

	c := metrics.ReportRuns.WithLabelValues("cron", "failed")
	before := testutil.ToFloat64(c)

	failed := run(models.RunKindCron, models.RunStatusFailed, "boom")

	failed.ReportName = "internal_report_for_metrics_test"
	failed.StartedAt = time.Now().Add(-time.Second)
	failed.FinishedAt = time.Now()
	r.finish(t.Context(), failed)

	assert.InDelta(t, 1, testutil.ToFloat64(c)-before, 0)

	scrape := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(
		scrape, httptest.NewRequest(http.MethodGet, "/metrics", http.NoBody),
	)
	require.Equal(t, http.StatusOK, scrape.Code)

	body := scrape.Body.String()
	assert.Contains(
		t,
		body,
		`sbot_report_runs_total{kind="cron",status="failed"}`,
	)
	assert.Contains(
		t,
		body,
		`sbot_report_run_duration_seconds_count{kind="cron"}`,
	)
	assert.NotContains(t, body, failed.ReportName)
	assert.NotContains(t, body, "sbot_report_last_success_timestamp_seconds")
	assert.NotRegexp(t, `[{,](report|card|login|token|ip)=`, body)
}

// TestFinishedRedactsSecrets проверяет удаление секретов из уведомления.
func TestFinishedRedactsSecrets(t *testing.T) {
	secret.Register("tok-12345")

	r, _, al := setup()
	r.finish(
		t.Context(),
		run(
			models.RunKindCron,
			models.RunStatusFailed,
			"GET /bottok-12345/x: boom",
		),
	)

	require.Len(t, al.texts, 1)
	assert.Contains(t, al.texts[0], "***")
	assert.NotContains(t, al.texts[0], "tok-12345")
}

// Дубль нейтрален: на нём нет уведомлений, восстановление приходит на следующем success.
func TestRecordDuplicateIsNeutral(t *testing.T) {
	r, _, al := setup()
	ctx := t.Context()

	r.finish(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	r.finish(ctx, run(models.RunKindCron, models.RunStatusFailed, "boom"))
	require.Len(t, al.texts, 1)

	dup := run(models.RunKindCron, models.RunStatusSkipped, "")

	dup.Reason = models.RunReasonDuplicate
	r.finish(ctx, dup)
	require.Len(t, al.texts, 1)

	r.finish(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	require.Len(t, al.texts, 2)
	assert.Contains(t, al.texts[1], "снова работает")
}
