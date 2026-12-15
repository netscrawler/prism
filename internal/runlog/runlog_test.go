package runlog

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"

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
	// insertErr задаёт ошибку записи запуска.
	insertErr error
	// hash содержит хеш предыдущего успешного запуска.
	hash string
	// hashErr задаёт ошибку чтения хеша.
	hashErr error
	// deleteCall считает удаления старых записей.
	deleteCall chan time.Time
}

func (s *fakeStore) ReserveID(context.Context) (int64, error) {
	return 1, nil
}

// Insert сохраняет тестовую запись запуска или возвращает заданную ошибку.
func (s *fakeStore) Insert(_ context.Context, run models.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.insertErr != nil {
		return s.insertErr
	}

	s.runs = append(s.runs, run)

	return nil
}

// LastStatus возвращает статус предыдущего тестового запуска.
func (s *fakeStore) LastStatus(
	_ context.Context,
	name string,
) (models.RunStatus, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.lastCalls++
	for _, r := range slices.Backward(s.runs) {
		if r.ReportName == name &&
			(r.Kind == models.RunKindCron || r.Kind == models.RunKindManual) &&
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

// DeleteOlderThan считает вызов удаления старых тестовых записей.
func (s *fakeStore) DeleteOlderThan(
	_ context.Context,
	before time.Time,
) (int64, error) {
	s.deleteCall <- before

	return 0, nil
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

// setup создаёт регистратор запусков и заглушки для теста.
func setup() (*Recorder, *fakeStore, *fakeAlerter) {
	st, al := &fakeStore{deleteCall: make(chan time.Time, 4)}, &fakeAlerter{}

	return New(st, al, nil, Config{}, slog.New(slog.DiscardHandler)), st, al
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

	h, ok := r.LastSuccessHash(t.Context(), "r1")
	assert.True(t, ok)
	assert.Equal(t, "h", h)

	st.hashErr = errors.New("db down")
	h, ok = r.LastSuccessHash(t.Context(), "r1")
	assert.False(t, ok)
	assert.Empty(t, h)
}

// TestFirstFailureAlerts проверяет уведомление при первом сбое отчёта.
func TestFirstFailureAlerts(t *testing.T) {
	r, _, al := setup()
	r.Record(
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
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "a"))
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "b"))
	assert.Len(t, al.texts, 1)
}

// TestRecovery проверяет уведомление после восстановления отчёта.
func TestRecovery(t *testing.T) {
	r, _, al := setup()
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "a"))
	r.Record(
		t.Context(),
		run(models.RunKindManual, models.RunStatusSuccess, ""),
	)
	require.Len(t, al.texts, 2)
	assert.Contains(t, al.texts[1], "снова работает")
	assert.Contains(t, al.texts[1], "(manual)")
}

// TestTestAndLKIgnored проверяет, что пробные запуски и запуски ЛК не меняют состояние уведомлений.
func TestTestAndLKIgnored(t *testing.T) {
	r, st, al := setup()
	r.Record(t.Context(), run(models.RunKindTest, models.RunStatusFailed, "a"))
	r.Record(t.Context(), run(models.RunKindLK, models.RunStatusFailed, "a"))
	assert.Empty(t, al.texts)
	assert.Zero(t, st.lastCalls)
	assert.Len(t, st.runs, 2)
}

// TestLKDoesNotMuteCronFailure проверяет, что запуск ЛК не скрывает сбой запуска по расписанию.
func TestLKDoesNotMuteCronFailure(t *testing.T) {
	r, _, al := setup()
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusSuccess, ""))
	r.Record(t.Context(), run(models.RunKindLK, models.RunStatusFailed, "x"))
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "y"))
	require.Len(t, al.texts, 1)
	assert.Contains(t, al.texts[0], "y")
}

// TestInsertErrorSkipsAlerts проверяет, что без записи итога уведомлений нет.
func TestInsertErrorSkipsAlerts(t *testing.T) {
	r, st, al := setup()

	st.insertErr = errors.New("db down")
	r.processRules = func(context.Context, models.Run) (bool, error) {
		t.Fatal("правила вызваны до записи итога запуска")

		return false, nil
	}

	assert.NotPanics(
		t,
		func() { r.Record(t.Context(), run(models.RunKindCron, models.RunStatusFailed, "a")) },
	)
	assert.Empty(t, al.texts)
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
	r.Record(ctx, run(models.RunKindTest, models.RunStatusFailed, "test"))
	r.Record(ctx, run("preview", models.RunStatusFailed, "preview"))
	r.Record(ctx, run(models.RunKindCron, models.RunStatusPartial, "partial"))
	r.Record(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	require.Empty(t, al.texts)

	r.Record(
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

	r.Record(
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

	r.Record(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "boom"),
	)
	r.Record(t.Context(), run(models.RunKindCron, models.RunStatusSkipped, ""))
	require.Len(t, al.texts, 2)
	require.Contains(t, al.texts[1], "снова работает")
}

func TestProductionRecordsSerializeUntilRulesAreChecked(t *testing.T) {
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

		r.Record(ctx, run(models.RunKindCron, models.RunStatusFailed, "boom"))
	}()

	<-failureChecking

	successStarted, successDone := make(chan struct{}), make(chan struct{})

	go func() {
		close(successStarted)
		defer close(successDone)

		r.Record(ctx, run(models.RunKindManual, models.RunStatusSuccess, ""))
	}()

	<-successStarted

	select {
	case <-successChecking:
		t.Error("success reached rule checking before failed completed it")
	case <-time.After(40 * time.Millisecond):
	}

	st.mu.Lock()

	hadOnlyFailed := st.lastCalls == 1 && len(st.runs) == 1 &&
		st.runs[0].Status == models.RunStatusFailed
	st.mu.Unlock()
	close(releaseFailure)
	<-failedDone
	<-successDone
	require.True(
		t,
		hadOnlyFailed,
		"success was recorded before failed completed rule checking",
	)
	require.Equal(t, []models.RunStatus{
		models.RunStatusFailed, models.RunStatusSuccess,
	}, []models.RunStatus{st.runs[0].Status, st.runs[1].Status})
}

// TestErrorEscapedAndTruncated проверяет экранирование HTML и ограничение длины ошибки в уведомлении.
func TestErrorEscapedAndTruncated(t *testing.T) {
	r, _, al := setup()
	r.Record(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "<script>"),
	)
	assert.Contains(t, al.texts[0], "&lt;script&gt;")
	assert.NotContains(t, al.texts[0], "<script>")

	r2, _, al2 := setup()
	r2.Record(
		t.Context(),
		run(
			models.RunKindCron,
			models.RunStatusFailed,
			strings.Repeat("я", 600),
		),
	)
	assert.Contains(t, al2.texts[0], "<pre>"+strings.Repeat("я", 500)+"…</pre>")
}

// TestStartCleansUp проверяет удаление устаревших записей журнала при запуске регистратора.
func TestStartCleansUp(t *testing.T) {
	r, st, _ := setup()
	ctx, cancel := context.WithCancel(t.Context())

	defer cancel()

	r.Start(ctx)

	select {
	case before := <-st.deleteCall:
		assert.WithinDuration(
			t,
			time.Now().Add(-720*time.Hour),
			before,
			time.Minute,
		)

	case <-time.After(time.Second):
		t.Fatal("cleanup was not called")
	}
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

// TestRecordCountsRun проверяет обновление счётчика запусков при записи результата.
func TestRecordCountsRun(t *testing.T) {
	r, st, _ := setup()

	st.insertErr = errors.New("db down") // метрика пишется и при ошибке БД

	c := metrics.ReportRuns.WithLabelValues("cron", "failed", "r1")
	before := testutil.ToFloat64(c)

	r.Record(
		t.Context(),
		run(models.RunKindCron, models.RunStatusFailed, "boom"),
	)

	assert.InDelta(t, 1, testutil.ToFloat64(c)-before, 0)
}

// TestRecordRedactsSecrets проверяет удаление секретов из записываемого текста ошибки.
func TestRecordRedactsSecrets(t *testing.T) {
	secret.Register("tok-12345")

	r, st, al := setup()
	r.Record(
		t.Context(),
		run(
			models.RunKindCron,
			models.RunStatusFailed,
			"GET /bottok-12345/x: boom",
		),
	)

	require.Len(t, st.runs, 1)
	assert.Contains(t, st.runs[0].Error, "***")
	assert.NotContains(t, st.runs[0].Error, "tok-12345")
	require.Len(t, al.texts, 1)
	assert.Contains(t, al.texts[0], "***")
	assert.NotContains(t, al.texts[0], "tok-12345")
}

// Дубль нейтрален: на нём нет уведомлений, восстановление приходит на следующем success.
func TestRecordDuplicateIsNeutral(t *testing.T) {
	r, _, al := setup()
	ctx := t.Context()

	r.Record(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	r.Record(ctx, run(models.RunKindCron, models.RunStatusFailed, "boom"))
	require.Len(t, al.texts, 1)

	dup := run(models.RunKindCron, models.RunStatusSkipped, "")

	dup.Reason = models.RunReasonDuplicate
	r.Record(ctx, dup)
	require.Len(t, al.texts, 1)

	r.Record(ctx, run(models.RunKindCron, models.RunStatusSuccess, ""))
	require.Len(t, al.texts, 2)
	assert.Contains(t, al.texts[1], "снова работает")
}

// TestRecordLastSuccessGauge проверяет обновление метрики последнего успешного запуска.
func TestRecordLastSuccessGauge(t *testing.T) {
	r, _, _ := setup()

	ok := run(models.RunKindCron, models.RunStatusSuccess, "")

	ok.ReportName = "last-success-test"
	ok.FinishedAt = time.Unix(1700000000, 0)
	r.Record(t.Context(), ok)

	g := metrics.ReportLastSuccess.WithLabelValues("last-success-test")
	assert.InDelta(t, 1700000000, testutil.ToFloat64(g), 0)

	part := run(models.RunKindCron, models.RunStatusPartial, "")

	part.ReportName = "last-success-test"
	part.FinishedAt = time.Unix(1700000999, 0)
	r.Record(t.Context(), part)

	assert.InDelta(t, 1700000000, testutil.ToFloat64(g), 0)

	tst := run(models.RunKindTest, models.RunStatusSuccess, "")

	tst.ReportName = "last-success-test"
	tst.FinishedAt = time.Unix(1700001999, 0)
	r.Record(t.Context(), tst)

	assert.InDelta(t, 1700000000, testutil.ToFloat64(g), 0)
}
