package telegram

import (
	"errors"
	"time"

	"support_bot/internal/delivery/outcome"
	"support_bot/internal/pkg/retry"

	"github.com/mymmrac/telego/telegoapi"
)

// Лимит Значения ниже ограничивают поведение повторных попыток доставки.
const (
	// maxRetryAfter ограничивает паузу после ответа Telegram о превышении лимита.
	maxRetryAfter = 60
)

// classify повторяет лишь ошибки соединения и подтверждённые отказы Telegram.
func classify(err error) error {
	if err == nil || outcome.BeforeSend(err) {
		return err
	}

	apiErr, ok := errors.AsType[*telegoapi.Error](err)
	if !ok || apiErr.ErrorCode < 400 {
		return retry.Permanent(outcome.MarkUnknown(err))
	}

	switch {
	case apiErr.ErrorCode == 429:
		if apiErr.Parameters == nil || apiErr.Parameters.RetryAfter <= 0 {
			return err
		}

		if apiErr.Parameters.RetryAfter > maxRetryAfter {
			return retry.Permanent(err)
		}

		return retry.After(
			err,
			time.Duration(apiErr.Parameters.RetryAfter)*time.Second,
		)

	case apiErr.ErrorCode >= 500:
		return err
	default:
		return retry.Permanent(err)
	}
}
