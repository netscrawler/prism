// Package service реализует операции Telegram-бота над отчётами и доставкой.
package service

import (
	"context"
	"math"
	"slices"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
)

// DeliveryProvider выполняет общие с ЛК операции настройки доставки.
type DeliveryProvider interface {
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
	lookup auth.TelegramPrincipalLookup
}

// NewDelivery создаёт сервис управления доставкой бота.
func NewDelivery(
	repo DeliveryProvider,
	lookup auth.TelegramPrincipalLookup,
) *Delivery {
	return &Delivery{repo: repo, lookup: lookup}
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
		return *chat.Channel != models.ChatTypeTg ||
			(*chat.Active && *chat.Membership == "member")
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

	if !cron.Actions.Edit {
		return auth.ErrPermissionDenied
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
