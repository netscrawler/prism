package handlers

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/shareddelivery"
	"prism/internal/tg_bot/middlewares"

	"github.com/google/uuid"
	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

const (
	cronPageSize = 15
)

// ListCrons показывает страницу расписаний с кнопками переключения.
func (h *AdminHandler) ListCrons(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	var offset int64

	if _, raw, ok := strings.Cut(query.Data, ";"); ok {
		var err error

		offset, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || offset < 0 {
			return middlewares.DenyCallback(ctx, query)
		}
	}

	return h.showCrons(ctx, query, offset, "Управление расписаниями")
}

func (h *AdminHandler) showCrons(
	ctx *th.Context,
	query telego.CallbackQuery,
	offset int64,
	message string,
) error {
	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	crons, total, err := h.delivery.ListCrons(tctx, cronPageSize, offset)
	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Не удалось получить список расписаний.",
			backMarkup,
		)
	}

	if offset != 0 && offset >= total {
		return h.RefreshDeliveryMenu(ctx, query)
	}

	if total == 0 {
		return editOrSend(
			ctx,
			query,
			"Список расписаний пуст.",
			backMarkup,
		)
	}

	rows := make([][]telego.InlineKeyboardButton, 0, len(crons)+2)
	for _, cron := range crons {
		action := "Включить"
		if *cron.Enabled {
			action = "Выключить"
		}

		rows = append(rows, []telego.InlineKeyboardButton{{
			Text:         action + " · " + *cron.Name,
			CallbackData: revisionCallback("cron_set", cron.ID, cron.Revision),
		}})
	}

	var navigation []telego.InlineKeyboardButton

	if offset > 0 {
		navigation = append(navigation, telego.InlineKeyboardButton{
			Text: "←",
			CallbackData: fmt.Sprintf(
				"list_cron;%d",
				max(0, offset-cronPageSize),
			),
		})
	}

	if int64(len(crons)) < total-offset {
		navigation = append(navigation, telego.InlineKeyboardButton{
			Text:         "→",
			CallbackData: fmt.Sprintf("list_cron;%d", offset+cronPageSize),
		})
	}

	if len(navigation) > 0 {
		rows = append(rows, navigation)
	}

	rows = append(rows, []telego.InlineKeyboardButton{backButton})

	return editOrSend(
		ctx,
		query,
		message,
		&telego.InlineKeyboardMarkup{InlineKeyboard: rows},
	)
}

// ToggleCron включает или выключает выбранное расписание.
func (h *AdminHandler) ToggleCron(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	id, revision, ok := parseRevisionCallback(query.Data)
	if !ok {
		return middlewares.DenyCallback(ctx, query)
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	err := h.delivery.ToggleCron(tctx, query.From.ID, id, revision)
	switch {
	case isStaleDelivery(err):
		return h.RefreshDeliveryMenu(ctx, query)
	case isDeniedDelivery(err):
		return middlewares.DenyCallback(ctx, query)
	case err != nil:
		return editOrSend(ctx, query, cronToggleError(err), backMarkup)

	default:
		return h.showCrons(ctx, query, 0, "Изменение расписания сохранено.")
	}
}

func cronToggleError(err error) string {
	if invalid, ok := errors.AsType[*shareddelivery.ValidationError](err); ok {
		for _, field := range invalid.Fields {
			if field.Path == "/cron" && field.Code == "impossible_date" {
				return "Указанной даты нет. Измените день месяца или месяц в кабинете."
			}
		}
	}

	return "Не удалось изменить расписание."
}

// RefreshDeliveryMenu предлагает открыть актуальное меню доставки.
func (h *AdminHandler) RefreshDeliveryMenu(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	return editOrSend(
		ctx,
		query,
		"Данные изменились. Обновите меню и повторите действие.",
		backMarkup,
	)
}

func revisionCallback(action string, id uuid.UUID, revision int64) string {
	return action + ";" + id.String() + ";" + strconv.FormatInt(revision, 36)
}

func parseRevisionCallback(data string) (uuid.UUID, int64, bool) {
	_, rest, _ := strings.Cut(data, ";")
	rawID, rawRevision, _ := strings.Cut(rest, ";")
	id, idErr := uuid.Parse(rawID)
	revision, revisionErr := strconv.ParseInt(rawRevision, 36, 64)

	return id, revision, idErr == nil && revisionErr == nil && revision > 0
}

func isStaleDelivery(err error) bool {
	var conflict *shareddelivery.RevisionConflictError

	return errors.As(err, &conflict) || errors.Is(err, models.ErrNotFound) ||
		errors.Is(err, shareddelivery.ErrNotFound)
}

func isDeniedDelivery(err error) bool {
	return errors.Is(err, auth.ErrInvalidCredentials) ||
		errors.Is(err, auth.ErrPermissionDenied) ||
		errors.Is(err, auth.ErrPasswordChangeRequired) ||
		errors.Is(err, auth.ErrLDAPUnavailable)
}
