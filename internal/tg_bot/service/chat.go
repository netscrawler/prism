// Package service реализует операции Telegram-бота над пользователями и чатами.
package service

import (
	"context"
	"fmt"
	"log/slog"

	"support_bot/internal/models"
)

// ChatProvider задаёт операции чтения и записи чатов для Telegram-сервиса.
type ChatProvider interface {
	// Create сохраняет новый чат.
	Create(ctx context.Context, chat *models.TgChatDTO) error
	// Exists проверяет наличие чата по chat_id — единственному реальному
	// уникальному ключу; title у чатов не уникален.
	Exists(ctx context.Context, chatID int64) (bool, error)
	// GetByTitle находит чат по его названию.
	GetByTitle(ctx context.Context, title string) (*models.TgChatDTO, error)
	// GetAll возвращает зарегистрированные чаты.
	GetAll(ctx context.Context) ([]models.TgChatDTO, error)
	// Delete удаляет чат по идентификатору Telegram.
	Delete(ctx context.Context, chatID int64) error
}

// Chat управляет чатами и уведомлениями администраторов.
type Chat struct {
	// repo читает и изменяет записи в хранилище.
	repo ChatProvider
	// notify отправляет уведомления администраторам.
	notify *Notify
	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewChat создаёт сервис чатов с хранилищем и отправителем уведомлений.
func NewChat(repo ChatProvider, notify *Notify, log *slog.Logger) *Chat {
	l := log.With(slog.Any("module", "tg_bot.service.chat"))

	return &Chat{
		repo:   repo,
		notify: notify,
		log:    l,
	}
}

// Add регистрирует новый чат. Дубликаты определяются по chat_id — реальному
// уникальному ключу; одинаковые title у разных Telegram-групп допустимы.
func (c *Chat) Add(ctx context.Context, chat *models.TgChatDTO) error {
	exists, err := c.repo.Exists(ctx, chat.ChatID)
	if err != nil {
		wrapped := fmt.Errorf("%w: check chat id: %w", models.ErrInternal, err)
		c.notify.SendAdminNotify(
			ctx,
			newAddNewChatErrorTemplate(*chat, wrapped),
		)

		return wrapped
	}

	if exists {
		c.notify.SendAdminNotify(
			ctx,
			newAddNewChatErrorTemplate(*chat, models.ErrAlreadyExist),
		)

		return models.ErrAlreadyExist
	}

	err = c.repo.Create(ctx, chat)
	if err != nil {
		c.notify.SendAdminNotify(ctx, newAddNewChatErrorTemplate(*chat, err))

		return fmt.Errorf("%w %w", models.ErrInternal, err)
	}

	c.notify.SendAdminNotify(ctx, newAddNewChatSuccessTemplate(*chat))

	return nil
}

// Remove удаляет зарегистрированный чат.
func (c *Chat) Remove(ctx context.Context, title string) error {
	ch, err := c.repo.GetByTitle(ctx, title)
	if err != nil {
		return err
	}

	chID := ch.ChatID

	return c.repo.Delete(ctx, chID)
}

// GetAll возвращает все зарегистрированные чаты.
func (c *Chat) GetAll(ctx context.Context) ([]models.TgChatDTO, error) {
	chats, err := c.repo.GetAll(ctx)
	if err != nil {
		return nil, err
	}

	return chats, nil
}

// GetByTitle находит чат по его названию.
func (c *Chat) GetByTitle(
	ctx context.Context,
	title string,
) (*models.TgChatDTO, error) {
	chats, err := c.repo.GetByTitle(ctx, title)
	if err != nil {
		return nil, err
	}

	return chats, nil
}
