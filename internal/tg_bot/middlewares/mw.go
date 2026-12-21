// Package middlewares проверяет и дополняет обновления Telegram-бота.
package middlewares

import (
	"context"
	"errors"
	"log/slog"

	"prism/internal/audit"
	"prism/internal/auth"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

const (
	// StaleCallback сообщает об изменившихся правах или устаревшей кнопке.
	StaleCallback = "Кнопка устарела или изменились права. Откройте меню и повторите действие."
	linkAccount   = "Для доступа к боту привяжите Telegram в личном кабинете."
)

// Mw проверяет доступ пользователя к маршрутам Telegram.
type Mw struct {
	lookup auth.TelegramPrincipalLookup
}

// NewMw создаёт фильтры доступа к маршрутам Telegram.
func NewMw(lookup auth.TelegramPrincipalLookup) *Mw {
	return &Mw{lookup: lookup}
}

// Authenticate заново загружает права отправителя для каждого апдейта.
func (mw *Mw) Authenticate(ctx *th.Context, update telego.Update) error {
	var user *telego.User

	switch {
	case update.Message != nil:
		user = update.Message.From
	case update.CallbackQuery != nil:
		user = &update.CallbackQuery.From
	default:
		return nil
	}

	if user == nil || user.ID <= 0 || user.IsBot {
		return nil
	}

	p, err := mw.lookup(ctx, user.ID)

	var refusal string

	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		refusal = linkAccount
	case errors.Is(err, auth.ErrLDAPUnavailable):
		refusal = "Нужно подтвердить права. Войдите в личный кабинет и повторите действие."
	case err != nil:
		slog.ErrorContext(
			ctx,
			"authenticate telegram account",
			slog.Any("error", err),
		)

		refusal = "Не удалось проверить доступ. Попробуйте позже."

	case p.MustChangePassword:
		refusal = "Смените пароль в личном кабинете и повторите действие."
	}

	if refusal != "" {
		if update.CallbackQuery != nil {
			return DenyCallback(ctx, *update.CallbackQuery)
		}

		// В общей теме нельзя раскрывать состояние учётки отправителя.
		if th.CommandEqual("topic")(ctx, update) {
			return nil
		}

		return Reply(ctx, *update.Message, refusal)
	}

	pass := auth.WithPrincipal(ctx.Context(), p)

	pass = audit.WithActor(
		pass,
		audit.Actor{ID: p.AccountID, Login: p.Login, Method: audit.MethodBot},
	)

	return ctx.WithContext(pass).Next(update)
}

// ViewerFilter пропускает обновления от учёток с доступом к боту.
func ViewerFilter(ctx context.Context, _ telego.Update) bool {
	p, ok := auth.PrincipalFrom(ctx)

	return ok && (p.Role == auth.RoleViewer || auth.IsEditorOrAdmin(p))
}

// EditorFilter пропускает обновления от редакторов и администраторов.
func EditorFilter(ctx context.Context, _ telego.Update) bool {
	p, ok := auth.PrincipalFrom(ctx)

	return ok && auth.IsEditorOrAdmin(p)
}

// DeliveryFilter пропускает обновления от управляющих доставкой.
func DeliveryFilter(ctx context.Context, _ telego.Update) bool {
	p, ok := auth.PrincipalFrom(ctx)

	return ok && auth.HasPerm(p, auth.PermManageDelivery)
}

// PrivateChatFilter защищает содержание отчётов и меню от участников групп.
func PrivateChatFilter(_ context.Context, update telego.Update) bool {
	if msg := update.Message; msg != nil {
		return msg.From != nil && msg.Chat.Type == telego.ChatTypePrivate &&
			msg.Chat.ID == msg.From.ID
	}

	if query := update.CallbackQuery; query != nil && query.Message != nil &&
		query.Message.IsAccessible() {
		chat := query.Message.GetChat()

		return chat.Type == telego.ChatTypePrivate && chat.ID == query.From.ID
	}

	return false
}

// DenyCallback отвечает на кнопку, которая больше недоступна.
func DenyCallback(ctx *th.Context, query telego.CallbackQuery) error {
	return ctx.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
		Text:            StaleCallback,
		ShowAlert:       true,
	})
}

// Reply отправляет текст в чат команды.
func Reply(ctx *th.Context, msg telego.Message, text string) error {
	_, err := ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID: msg.Chat.ChatID(),
		Text:   text,
	})

	return err
}
