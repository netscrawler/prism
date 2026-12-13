package tgbot

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"support_bot/internal/auth"

	"github.com/mymmrac/telego"
)

const (
	linkPrivateChat = "Привязка Telegram доступна только в личном чате с ботом."
	linkInvalidCode = "Код привязки не принят. Получите новый код в личном кабинете."
	linkConflict    = "Telegram уже привязан. Сначала отмените действующую привязку."
	linkUnavailable = "Не удалось выполнить привязку. Попробуйте позже."
	linkSuccess     = "Telegram привязан."
)

// telegramLinkReply применяет код от имени отправителя и возвращает безопасный текст ответа.
func telegramLinkReply(
	ctx context.Context,
	msg telego.Message,
	limiter *auth.TelegramLinkLimiter,
	apply func(context.Context, string, int64) error,
) string {
	if msg.Chat.Type != telego.ChatTypePrivate {
		return linkPrivateChat
	}

	if msg.From == nil || msg.From.ID <= 0 || msg.From.IsBot ||
		!limiter.Allow(msg.From.ID) {
		return linkInvalidCode
	}

	args := strings.Fields(msg.Text)
	if len(args) != 2 {
		return linkInvalidCode
	}

	err := apply(ctx, args[1], msg.From.ID)
	switch {
	case err == nil:
		return linkSuccess
	case errors.Is(err, auth.ErrInvalidTelegramLinkCode):
		return linkInvalidCode
	case errors.Is(err, auth.ErrTelegramAlreadyLinked):
		return linkConflict
	default:
		slog.ErrorContext(
			ctx,
			"apply telegram link code",
			slog.Any("error", err),
		)

		return linkUnavailable
	}
}
