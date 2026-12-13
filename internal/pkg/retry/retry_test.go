package retry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/pkg/secret"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// errBoom — тестовая ошибка неудачной попытки.
var errBoom = errors.New("boom")

// TestDo_SuccessOnSecondAttempt проверяет успешное выполнение после одной повторной попытки.
func TestDo_SuccessOnSecondAttempt(t *testing.T) {
	calls := 0
	err := Do(
		context.Background(),
		Delays{time.Millisecond},
		nil,
		"op",
		func(context.Context) error {
			calls++
			if calls == 1 {
				return errBoom
			}

			return nil
		},
	)

	if err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_AllFail проверяет возврат последней ошибки после исчерпания попыток.
func TestDo_AllFail(t *testing.T) {
	delays := Delays{time.Millisecond, time.Millisecond}
	calls := 0
	err := Do(
		context.Background(),
		delays,
		nil,
		"op",
		func(context.Context) error {
			calls++

			return errBoom
		},
	)

	if !errors.Is(err, errBoom) || calls != len(delays)+1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_Permanent проверяет отсутствие повторов после постоянной ошибки.
func TestDo_Permanent(t *testing.T) {
	calls := 0
	err := Do(
		context.Background(),
		Delays{time.Millisecond},
		nil,
		"op",
		func(context.Context) error {
			calls++

			return Permanent(errBoom)
		},
	)

	if !errors.Is(err, errBoom) ||
		calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_AfterOverridesDelay проверяет замену обычной паузы заданным временем.
func TestDo_AfterOverridesDelay(t *testing.T) {
	calls := 0
	start := time.Now()
	err := Do(
		context.Background(),
		Delays{time.Hour},
		nil,
		"op",
		func(context.Context) error {
			calls++
			if calls == 1 {
				return After(errBoom, time.Millisecond)
			}

			return nil
		},
	)

	if err != nil || calls != 2 || time.Since(start) > time.Minute {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_AfterUnwrappedWhenExhausted проверяет возврат исходной ошибки после исчерпания повторов.
func TestDo_AfterUnwrappedWhenExhausted(t *testing.T) {
	err := Do(
		context.Background(),
		nil,
		nil,
		"op",
		func(context.Context) error {
			return After(errBoom, time.Hour)
		},
	)
	if err != errBoom { //nolint:errorlint // проверяем отсутствие обёртки
		t.Fatalf("err=%v", err)
	}
}

// TestDo_CancelDuringPause проверяет отмену операции во время ожидания повтора.
func TestDo_CancelDuringPause(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)

	start := time.Now()
	calls := 0
	err := Do(ctx, Delays{time.Hour}, nil, "op", func(context.Context) error {
		calls++

		return errBoom
	})

	if !errors.Is(err, context.Canceled) || calls != 1 ||
		time.Since(start) > time.Minute {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_EmptyDelays проверяет единственную попытку при пустом списке пауз.
func TestDo_EmptyDelays(t *testing.T) {
	calls := 0
	err := Do(
		context.Background(),
		nil,
		nil,
		"op",
		func(context.Context) error {
			calls++

			return errBoom
		},
	)

	if !errors.Is(err, errBoom) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

// TestDo_Metrics проверяет метрики времени и числа повторов.
func TestDo_Metrics(t *testing.T) {
	retries := metrics.DeliveryRetries.WithLabelValues("metrics_op")
	failures := metrics.DeliveryFailures.WithLabelValues("metrics_op", "other")
	r0, f0 := testutil.ToFloat64(retries), testutil.ToFloat64(failures)

	calls := 0

	err := Do(context.Background(), Delays{time.Millisecond}, nil, "metrics_op",
		func(context.Context) error {
			calls++
			if calls == 1 {
				return errBoom
			}

			return nil
		})
	if err != nil {
		t.Fatal(err)
	}

	if d := testutil.ToFloat64(retries) - r0; d != 1 {
		t.Fatalf("retries delta=%v", d)
	}

	if d := testutil.ToFloat64(failures) - f0; d != 0 {
		t.Fatalf("failures delta=%v", d)
	}
}

// TestDo_SentMetric проверяет метрику успешной доставки.
func TestDo_SentMetric(t *testing.T) {
	sent := metrics.DeliverySent.WithLabelValues("sent_op")
	s0 := testutil.ToFloat64(sent)
	calls := 0

	err := Do(context.Background(), Delays{time.Millisecond}, nil, "sent_op",
		func(context.Context) error {
			calls++
			if calls == 1 {
				return errBoom
			}

			return nil
		})
	if err != nil {
		t.Fatal(err)
	}

	if d := testutil.ToFloat64(sent) - s0; d != 1 {
		t.Fatalf("sent delta=%v", d)
	}
}

// TestDo_FailureReasonTimeout проверяет причину сбоя по тайм-ауту в метрике.
func TestDo_FailureReasonTimeout(t *testing.T) {
	failures := metrics.DeliveryFailures.WithLabelValues("reason_op", "timeout")
	f0 := testutil.ToFloat64(failures)

	err := Do(context.Background(), nil, nil, "reason_op",
		func(context.Context) error {
			return Permanent(fmt.Errorf("x: %w", context.DeadlineExceeded))
		})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	if d := testutil.ToFloat64(failures) - f0; d != 1 {
		t.Fatalf("failures delta=%v", d)
	}
}

// TestDo_RedactsSecretInLog проверяет маскирование секрета в журнале повтора.
func TestDo_RedactsSecretInLog(t *testing.T) {
	secret.Register("retry-tok-777")

	var buf bytes.Buffer

	log := slog.New(slog.NewTextHandler(&buf, nil))
	calls := 0

	err := Do(
		context.Background(),
		Delays{time.Millisecond},
		log,
		"op",
		func(context.Context) error {
			calls++
			if calls == 1 {
				return errors.New("Get https://api/botretry-tok-777/x: EOF")
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if strings.Contains(out, "retry-tok-777") || !strings.Contains(out, "***") {
		t.Fatalf("log=%s", out)
	}
}
