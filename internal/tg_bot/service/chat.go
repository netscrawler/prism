// Package service реализует операции Telegram-бота над отчётами и чатами.
package service

import (
	"context"
	"fmt"

	"support_bot/internal/auth"
	"support_bot/internal/models"
)

// ChatProvider задаёт операции чтения и записи чатов для Telegram-сервиса.
type ChatProvider interface {
	// Create сохраняет новый чат.
	Create(ctx context.Context, chat *models.TgChatDTO) error
	// Exists проверяет наличие чата по chat_id — единственному реальному
	// уникальному ключу; title у чатов не уникален.
	Exists(ctx context.Context, chatID int64) (bool, error)
	// GetByID находит чат по идентификатору записи.
	GetByID(ctx context.Context, id int32) (*models.TgChatDTO, error)
	// GetAll возвращает зарегистрированные чаты.
	GetAll(ctx context.Context) ([]models.TgChatDTO, error)
	// Delete удаляет чат по идентификатору записи.
	Delete(ctx context.Context, id int32) error
}

// Chat управляет чатами и уведомлениями администраторов.
type Chat struct {
	// repo читает и изменяет записи в хранилище.
	repo ChatProvider
	// notify отправляет уведомления администраторам.
	notify *Notify
	// lookup повторно проверяет права перед записью.
	lookup auth.TelegramPrincipalLookup
}

// NewChat создаёт сервис чатов с хранилищем и отправителем уведомлений.
func NewChat(
	repo ChatProvider,
	notify *Notify,
	lookup auth.TelegramPrincipalLookup,
) *Chat {
	return &Chat{
		repo:   repo,
		notify: notify,
		lookup: lookup,
	}
}

// Add регистрирует новый чат. Дубликаты определяются по chat_id — реальному
// уникальному ключу; одинаковые title у разных Telegram-групп допустимы.
func (c *Chat) Add(
	ctx context.Context,
	telegramID int64,
	chat *models.TgChatDTO,
) error {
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

	if accessErr := authorizeDelivery(
		ctx,
		c.lookup,
		telegramID,
	); accessErr != nil {
		return accessErr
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
func (c *Chat) Remove(ctx context.Context, telegramID int64, id int32) error {
	if err := authorizeDelivery(ctx, c.lookup, telegramID); err != nil {
		return err
	}

	return c.repo.Delete(ctx, id)
}

// GetAll возвращает все зарегистрированные чаты.
func (c *Chat) GetAll(ctx context.Context) ([]models.TgChatDTO, error) {
	return c.repo.GetAll(ctx)
}

// GetByID находит чат по идентификатору записи.
func (c *Chat) GetByID(
	ctx context.Context,
	id int32,
) (*models.TgChatDTO, error) {
	return c.repo.GetByID(ctx, id)
}
