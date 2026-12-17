// Package service реализует операции Telegram-бота над отчётами и доставкой.
package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/mymmrac/telego"
)

// DeliveryProvider выполняет общие с ЛК операции настройки доставки.
type DeliveryProvider interface {
	Create(
		context.Context,
		shareddelivery.Kind,
		shareddelivery.WriteInput,
	) (shareddelivery.Entity, error)
	Get(
		context.Context,
		shareddelivery.Kind,
		uuid.UUID,
	) (shareddelivery.Entity, shareddelivery.Usage, error)
	List(
		context.Context,
		shareddelivery.Kind,
		string,
		int64,
		int64,
	) ([]shareddelivery.Entity, int64, error)
	Update(
		context.Context,
		shareddelivery.Kind,
		uuid.UUID,
		int64,
		shareddelivery.WriteInput,
	) (shareddelivery.Entity, []shareddelivery.Report, error)
	Delete(
		context.Context,
		shareddelivery.Kind,
		uuid.UUID,
		int64,
	) (*models.SchedulerStatus, error)
}

// Delivery управляет чатами и расписаниями бота.
type Delivery struct {
	repo   DeliveryProvider
	notify *Notify
	lookup auth.TelegramPrincipalLookup
}

// NewDelivery создаёт сервис управления доставкой бота.
func NewDelivery(
	repo DeliveryProvider,
	notify *Notify,
	lookup auth.TelegramPrincipalLookup,
) *Delivery {
	return &Delivery{repo: repo, notify: notify, lookup: lookup}
}

// AddChat регистрирует новый Telegram-чат и уведомляет администраторов.
func (d *Delivery) AddChat(
	ctx context.Context,
	telegramID int64,
	chat telego.Chat,
) error {
	if err := authorizeDelivery(ctx, d.lookup, telegramID); err != nil {
		return err
	}

	_, err := d.repo.Create(ctx, shareddelivery.Chat, shareddelivery.WriteInput{
		Chat: shareddelivery.ChatInput{
			ChatID:      strconv.FormatInt(chat.ID, 10),
			Channel:     models.ChatTypeTg,
			Type:        chat.Type,
			Title:       &chat.Title,
			Description: &chat.Username,
			Active:      new(false),
		},
	})
	if errors.Is(err, shareddelivery.ErrKeyConflict) {
		err = models.ErrAlreadyExist
	} else if err != nil && !errors.Is(err, auth.ErrPermissionDenied) {
		err = fmt.Errorf("%w: create chat: %w", models.ErrInternal, err)
	}

	d.notify.SendAdminNotify(ctx, addChatNotification(chat, err))

	return err
}

func addChatNotification(chat telego.Chat, err error) string {
	details := fmt.Sprintf("Чат: \n\tID: %d\n\tTitle: %s", chat.ID, chat.Title)
	if err != nil {
		return fmt.Sprintf(
			"Ошибка добавления нового чата:\n%s\nОшибка: %s",
			details,
			err,
		)
	}

	return "Добавлен новый чат в рассылку: " + details
}

// RemoveChat удаляет Telegram-чат по ревизии из кнопки подтверждения.
func (d *Delivery) RemoveChat(
	ctx context.Context,
	telegramID int64,
	id uuid.UUID,
	revision int64,
) error {
	if err := authorizeDelivery(ctx, d.lookup, telegramID); err != nil {
		return err
	}

	if _, err := d.GetChat(ctx, id); err != nil {
		return err
	}

	_, err := d.repo.Delete(ctx, shareddelivery.Chat, id, revision)

	return err
}

// ListChats возвращает неактивные Telegram-чаты.
func (d *Delivery) ListChats(
	ctx context.Context,
) ([]shareddelivery.Entity, error) {
	chats, _, err := d.repo.List(ctx, shareddelivery.Chat, "", math.MaxInt64, 0)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(chats, func(chat shareddelivery.Entity) bool {
		return *chat.Channel != models.ChatTypeTg || *chat.Active
	}), nil
}

// GetChat возвращает Telegram-чат.
func (d *Delivery) GetChat(
	ctx context.Context,
	id uuid.UUID,
) (shareddelivery.Entity, error) {
	chat, _, err := d.repo.Get(ctx, shareddelivery.Chat, id)
	if err == nil && *chat.Channel != models.ChatTypeTg {
		err = models.ErrNotFound
	}

	return chat, err
}

// ListCrons возвращает страницу расписаний.
func (d *Delivery) ListCrons(
	ctx context.Context,
	limit, offset int64,
) ([]shareddelivery.Entity, int64, error) {
	return d.repo.List(ctx, shareddelivery.Cron, "", limit, offset)
}

// ToggleCron меняет только признак включения выбранной ревизии крона.
func (d *Delivery) ToggleCron(
	ctx context.Context,
	telegramID int64,
	id uuid.UUID,
	revision int64,
) error {
	if err := authorizeDelivery(ctx, d.lookup, telegramID); err != nil {
		return err
	}

	cron, _, err := d.repo.Get(ctx, shareddelivery.Cron, id)
	if err != nil {
		return err
	}

	if cron.Revision != revision {
		return &shareddelivery.RevisionConflictError{Current: cron.Revision}
	}

	_, _, err = d.repo.Update(
		ctx,
		shareddelivery.Cron,
		id,
		revision,
		shareddelivery.WriteInput{
			Cron: shareddelivery.CronInput{
				Name:        *cron.Name,
				Cron:        *cron.Cron,
				Description: cron.Description,
				Enabled:     new(!*cron.Enabled),
				EventType:   cron.EventType,
			},
		},
	)

	return err
}
