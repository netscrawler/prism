// Package runlog пишет журнал запусков отчётов и уведомляет о смене состояния сбой/норма.
package runlog

import (
	"context"
	"fmt"
	"hash/maphash"
	"html"
	"log/slog"
	"sync"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
)

// Значения ниже задают ограничения и интервалы журнала запусков.
const (
	// maxErrRunes ограничивает длину текста ошибки в уведомлении числом рун.
	maxErrRunes = 500
	// cleanupInterval задаёт период удаления устаревших записей журнала.
	cleanupInterval = 24 * time.Hour
	// defaultRetain задаёт срок хранения записей без явной настройки.
	defaultRetain = 720 * time.Hour
)

// Store хранит историю запусков и возвращает сведения о предыдущих запусках.
type Store interface {
	// ReserveID выделяет идентификатор запуска до исполнения графа.
	ReserveID(ctx context.Context) (int64, error)
	// Insert сохраняет запись запуска отчёта.
	Insert(ctx context.Context, run models.Run) error
	// LastStatus возвращает статус предыдущего запуска отчёта и признак его наличия.
	LastStatus(
		ctx context.Context,
		reportName string,
	) (models.RunStatus, bool, error)
	// LastSuccessHash возвращает хеш данных последнего успешного запуска.
	LastSuccessHash(
		ctx context.Context,
		reportName string,
	) (string, bool, error)
	// DeleteOlderThan удаляет записи старше заданного времени и возвращает их число.
	DeleteOlderThan(ctx context.Context, before time.Time) (int64, error)
}

// Recorder записывает историю запусков, метрики и уведомления о смене состояния.
type Recorder struct {
	// store хранит записи запусков отчётов.
	store Store
	// alerter отправляет уведомления при смене состояния.
	alerter Alerter
	// processRules запускает правила после записи итога.
	processRules func(context.Context, models.Run) (bool, error)
	// cfg содержит настройки уведомлений или срока хранения.
	cfg Config
	// log записывает ошибки журнала и уведомлений.
	log *slog.Logger
	// Блокировки удерживают порядок записи и проверки правил одного отчёта.
	reportLockSeed maphash.Seed
	reportLocks    [32]sync.Mutex
}

// New создаёт регистратор запусков с заданным сроком хранения.
func New(
	store Store,
	alerter Alerter,
	processRules func(context.Context, models.Run) (bool, error),
	cfg Config,
	log *slog.Logger,
) *Recorder {
	if cfg.Retention <= 0 {
		cfg.Retention = defaultRetain
	}

	return &Recorder{
		store:          store,
		alerter:        alerter,
		processRules:   processRules,
		cfg:            cfg,
		log:            log,
		reportLockSeed: maphash.MakeSeed(),
	}
}

// ReserveID выделяет идентификатор запуска до исполнения графа.
func (r *Recorder) ReserveID(ctx context.Context) (int64, error) {
	return r.store.ReserveID(ctx)
}

// Record пишет запуск и для cron/manual уведомляет о переходе сбой <-> норма.
// test и lk в состоянии уведомлений не участвуют.
func (r *Recorder) Record(ctx context.Context, run models.Run) {
	text := r.record(ctx, run)
	if text == "" {
		return
	}

	if err := r.alerter.Alert(ctx, text); err != nil {
		r.log.ErrorContext(
			ctx,
			"runlog: send notification",
			"report",
			run.ReportName,
			"error",
			err,
		)
	}
}

func (r *Recorder) record(ctx context.Context, run models.Run) string {
	track := run.Kind == models.RunKindCron || run.Kind == models.RunKindManual
	if track {
		hash := maphash.String(r.reportLockSeed, run.ReportName)
		lock := &r.reportLocks[hash%uint64(len(r.reportLocks))]

		lock.Lock()
		defer lock.Unlock()
	}

	var (
		prev             models.RunStatus
		hasPrev, prevErr bool
	)

	if track {
		var err error

		prev, hasPrev, err = r.store.LastStatus(ctx, run.ReportName)
		if err != nil {
			prevErr = true

			r.log.ErrorContext(
				ctx,
				"runlog: read previous status",
				"report",
				run.ReportName,
				"error",
				err,
			)
		}
	}

	run.Error = secret.Redact(run.Error)

	metrics.ReportRuns.WithLabelValues(string(run.Kind), string(run.Status), run.ReportName).
		Inc()
	metrics.ReportRunDuration.WithLabelValues(string(run.Kind), run.ReportName).
		Observe(run.FinishedAt.Sub(run.StartedAt).Seconds())

	// test/lk не должны маскировать падающий по cron отчёт.
	if track && run.Status == models.RunStatusSuccess {
		metrics.ReportLastSuccess.WithLabelValues(run.ReportName).
			Set(float64(run.FinishedAt.Unix()))
	}

	if err := r.store.Insert(ctx, run); err != nil {
		r.log.ErrorContext(
			ctx,
			"runlog: write run",
			"report",
			run.ReportName,
			"error",
			err,
		)

		return ""
	}

	// Дубль нейтрален: не уведомляет и не считается предыдущим запуском.
	if !track ||
		run.Status == models.RunStatusSkipped &&
			run.Reason == models.RunReasonDuplicate {
		return ""
	}

	if !r.allowFallback(ctx, run) {
		return ""
	}

	return fallbackText(run, hasPrev && prev.IsFailure(), prevErr)
}

func (r *Recorder) allowFallback(ctx context.Context, run models.Run) bool {
	if r.processRules == nil {
		return true
	}

	matched, err := r.processRules(ctx, run)
	if err != nil {
		r.log.ErrorContext(
			ctx,
			"runlog: process alert rules",
			"reason",
			metrics.Reason(err),
		)

		return false
	}

	return !matched
}

func fallbackText(run models.Run, prevBad, prevErr bool) string {
	switch {
	case run.Status.IsFailure() && !prevBad:
		return fmt.Sprintf(
			"⚠️ Отчёт <b>%s</b> (%s): %s\n<pre>%s</pre>",
			html.EscapeString(run.ReportName),
			run.Kind,
			run.Status,
			html.EscapeString(truncate(run.Error)),
		)

	case !run.Status.IsFailure() && prevBad && !prevErr:
		return fmt.Sprintf(
			"✅ Отчёт <b>%s</b> снова работает (%s)",
			html.EscapeString(run.ReportName),
			run.Kind,
		)

	default:
		return ""
	}
}

// LastSuccessHash — хэш данных последнего успешного запуска. Ошибка store → ("", false):
// лучше дубль, чем потеря отправки.
func (r *Recorder) LastSuccessHash(
	ctx context.Context,
	report string,
) (string, bool) {
	h, ok, err := r.store.LastSuccessHash(ctx, report)
	if err != nil {
		r.log.WarnContext(
			ctx,
			"runlog: read previous run hash",
			"report",
			report,
			"error",
			err,
		)

		return "", false
	}

	return h, ok
}

// truncate режет по рунам (до экранирования), чтобы не порвать UTF-8 и HTML-сущности.
func truncate(s string) string {
	rs := []rune(s)
	if len(rs) <= maxErrRunes {
		return s
	}

	return string(rs[:maxErrRunes]) + "…"
}

// Start раз в сутки удаляет записи старше retention; выходит по ctx.Done().
func (r *Recorder) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(cleanupInterval)
		defer t.Stop()

		for {
			n, err := r.store.DeleteOlderThan(
				ctx,
				time.Now().Add(-r.cfg.Retention),
			)
			if err != nil {
				r.log.ErrorContext(ctx, "runlog: purge journal", "error", err)
			} else {
				r.log.InfoContext(ctx, "runlog: purge journal", "deleted", n)
			}

			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
