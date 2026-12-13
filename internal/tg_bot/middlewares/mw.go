// Package middlewares проверяет и дополняет обновления Telegram-бота.
package middlewares

import (
	"context"
	"log/slog"

	"support_bot/internal/models"

	"github.com/mymmrac/telego"
)

// UserProvider задаёт доступ к пользователям для проверки прав.
type UserProvider interface {
	// IsAllowed возвращает роль пользователя Telegram или ошибку отказа в доступе.
	IsAllowed(ctx context.Context, id int64) (string, error)
}

// Mw проверяет доступ пользователя к маршрутам Telegram.
type Mw struct {
	// userPr загружает пользователя для проверки доступа.
	userPr UserProvider
	// l записывает результат проверки доступа.
	l *slog.Logger
}

// NewMw создаёт фильтры доступа к маршрутам Telegram.
func NewMw(uPr UserProvider) *Mw {
	l := slog.Default()

	return &Mw{
		l:      l,
		userPr: uPr,
	}
}

// AdminFilter пропускает только обновления от администраторов.
func (mw Mw) AdminFilter(ctx context.Context, update telego.Update) bool {
	var userID int64

	switch {
	case update.Message != nil && update.Message.From != nil:
		userID = update.Message.From.ID
	case update.CallbackQuery != nil:
		userID = update.CallbackQuery.From.ID
	default:
		return false
	}

	role, err := mw.userPr.IsAllowed(ctx, userID)
	if err != nil || role == models.Denied || role == models.UserRole {
		mw.l.ErrorContext(
			ctx,
			"unautorized admin access attempt",
			slog.Any("user", userID),
		)

		return false
	}

	return role == models.AdminRole || role == models.PrimaryAdminRole
}

// UserFilter пропускает только обновления от зарегистрированных пользователей.
func (mw Mw) UserFilter(ctx context.Context, update telego.Update) bool {
	var userID int64

	switch {
	case update.Message != nil && update.Message.From != nil:
		userID = update.Message.From.ID
	case update.CallbackQuery != nil:
		userID = update.CallbackQuery.From.ID
	default:
		return false
	}

	role, err := mw.userPr.IsAllowed(ctx, userID)
	if err != nil || role == models.Denied {
		mw.l.ErrorContext(
			ctx,
			"unautorized user access attempt",
			slog.Any("user", userID),
		)

		return false
	}

	return role == models.AdminRole || role == models.PrimaryAdminRole ||
		role == models.UserRole
}

// func (mw *Mw) UserAuthMiddleware(next telebot.HandlerFunc) telebot.HandlerFunc {
//	return func(c telebot.Context) error {
//		var user *telebot.User
//
//		user = c.Sender()
//		if c.Query() != nil {
//			user = c.Query().Sender
//		}
//
//		ctx := logger.AppendCtx(context.Background(),
//			slog.Any("userID", user.ID),
//			slog.Any("username", user.Username),
//			slog.Any("name", user.FirstName),
//			slog.Any("from_id", c.Chat().ID),
//			slog.Any("chat_name", c.Chat().Title),
//		)
//
//		role, err := mw.userPr.IsAllowed(ctx, user.ID)
//
//		if err != nil || role == models.Denied {
//			mw.l.InfoContext(
//				ctx,
//				"unauthorized access attempt",
//			)
//
//			if err != nil {
//				mw.l.InfoContext(ctx, "error check user", slog.Any("error", err))
//			}
//
//			return nil // Не выдаём ошибку пользователю
//		}
//
//		c.Set("role", role)
//
//		return next(c)
//	}
//}
//
// func (mw *Mw) AdminAuthMiddleware(next telebot.HandlerFunc) telebot.HandlerFunc {
//	return func(c telebot.Context) error {
//		var user *telebot.User
//
//		user = c.Sender()
//		if c.Query() != nil {
//			user = c.Query().Sender
//		}
//
//		ctx := logger.AppendCtx(context.Background(),
//			slog.Any("userID", user.ID),
//			slog.Any("username", user.Username),
//			slog.Any("name", user.FirstName),
//			slog.Any("from_id", c.Chat().ID),
//			slog.Any("chat_name", c.Chat().Title),
//		)
//
//		role, err := mw.userPr.IsAllowed(ctx, user.ID)
//
//		if err != nil || role == models.Denied || role == models.UserRole {
//			mw.l.InfoContext(
//				ctx,
//				"unauthorized admin access attempt",
//			)
//
//			if err != nil {
//				mw.l.InfoContext(ctx, "error check user", slog.Any("error", err))
//			}
//
//			return nil // Не выдаём ошибку пользователю
//		}
//
//		// Добавляем роль в контекст, если юзер есть
//		c.Set("role", role)
//
//		return next(c)
//	}
//}
