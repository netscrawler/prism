// Package retry повторяет операции после временных ошибок.
package retry

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/pkg/secret"
)

// Delays задаёт паузы между попытками [Do]; число попыток на единицу больше числа пауз.
type Delays []time.Duration

// permanentError запрещает повтор операции после ошибки.
type permanentError struct {
	// err — исходная неповторяемая ошибка.
	err error
}

// Error возвращает текст исходной неповторяемой ошибки.
func (e permanentError) Error() string { return e.err.Error() }

// Unwrap возвращает исходную неповторяемую ошибку.
func (e permanentError) Unwrap() error { return e.err }

// afterError задаёт паузу перед повтором операции.
type afterError struct {
	// err — исходная временная ошибка.
	err error
	// d — требуемая пауза перед следующей попыткой.
	d time.Duration
}

// Error возвращает текст исходной временной ошибки.
func (e afterError) Error() string { return e.err.Error() }

// Unwrap возвращает исходную временную ошибку.
func (e afterError) Unwrap() error { return e.err }

// Permanent помечает ошибку как неповторяемую.
func Permanent(err error) error {
	if err == nil {
		return nil
	}

	return permanentError{err}
}

// After помечает ошибку как повторяемую через d (вместо штатной паузы).
func After(err error, d time.Duration) error {
	if err == nil {
		return nil
	}

	return afterError{err, d}
}

// Do повторяет fn до успеха, ошибки [Permanent] или исчерпания заданных пауз.
func Do(
	ctx context.Context,
	delays Delays,
	log *slog.Logger,
	op string,
	fn func(context.Context) error,
) (res error) {
	if log == nil {
		log = slog.Default()
	}

	start := time.Now()

	defer func() {
		metrics.DeliveryDuration.WithLabelValues(op).
			Observe(time.Since(start).Seconds())

		if res == nil {
			metrics.DeliverySent.WithLabelValues(op).Inc()
		}
	}()

	for i := 0; ; i++ {
		err := fn(ctx)
		if err == nil {
			return nil
		}

		if p, ok := errors.AsType[permanentError](err); ok {
			metrics.DeliveryFailures.WithLabelValues(op, metrics.Reason(p.err)).
				Inc()

			return p.err
		}

		a, isAfter := errors.AsType[afterError](err)
		if isAfter {
			err = a.err
		}

		if ctx.Err() != nil {
			return err
		}

		if i >= len(delays) {
			metrics.DeliveryFailures.WithLabelValues(op, metrics.Reason(err)).
				Inc()

			return err
		}

		d := delays[i]
		if isAfter {
			d = a.d
		}

		metrics.DeliveryRetries.WithLabelValues(op).Inc()
		log.WarnContext(
			ctx,
			"retry",
			"op",
			op,
			"attempt",
			i+2,
			"delay",
			d,
			"error",
			secret.Redact(err.Error()),
		)

		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			timer.Stop()

			return ctx.Err()

		case <-timer.C:
		}
	}
}
