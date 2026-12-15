// Package orchestrator координирует запуск, доставку и очистку отчётов.
package orchestrator

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/runlog"
)

// msgDeleter удаляет ранее отправленное сообщение через транспорт доставки.
type msgDeleter interface {
	// DeleteMsg удаляет сообщение из транспорта доставки.
	DeleteMsg(ctx context.Context, msg models.SentMessage) error
}

// deleterStore управляет блокировкой, отметкой и очисткой отправленных сообщений.
type deleterStore interface {
	// WithLockedMsgsToDelete обрабатывает ожидающие удаления сообщения под блокировкой.
	WithLockedMsgsToDelete(
		ctx context.Context,
		fn func(ctx context.Context, msg models.SentMessage) (markDeleted bool),
	) error
	// RemoveDeletedMessages удаляет отмеченные записи и возвращает их число.
	RemoveDeletedMessages(ctx context.Context) (int64, error)
	// MarkEndOfDayMsgDeleted помечает вчерашние итоговые сообщения удалёнными.
	MarkEndOfDayMsgDeleted(ctx context.Context) error
}

// Deleter удаляет ранее доставленные сообщения по событиям очистки.
type Deleter struct {
	// tgDel удаляет сообщения из Telegram.
	tgDel msgDeleter
	// maxDel удаляет сообщения из Max.
	maxDel msgDeleter

	// repo хранит отправленные сообщения и их отметки удаления.
	repo deleterStore
	// alerter уведомляет администраторов об окончательных ошибках очистки.
	alerter runlog.Alerter

	// evC принимает события удаления сообщений.
	evC chan models.Event

	// log записывает ход работы и ошибки.
	log *slog.Logger
}

// NewDeleter создаёт обработчик удаления сообщений для Telegram и Max.
func NewDeleter(
	evC chan models.Event,
	tgDel msgDeleter,
	maxDel msgDeleter,
	repo deleterStore,
	alerter runlog.Alerter,
	log *slog.Logger,
) *Deleter {
	l := log.With(slog.Any("module", "deleter"))

	return &Deleter{
		tgDel:   tgDel,
		maxDel:  maxDel,
		repo:    repo,
		alerter: alerter,
		log:     l,
		evC:     evC,
	}
}

// Start запускает обработку событий в отдельной горутине до отмены контекста.
func (d *Deleter) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				d.log.InfoContext(
					ctx,
					"context canceled deleter stopped",
					slog.Any("err", ctx.Err()),
				)

				return

			case e, ok := <-d.evC:
				if !ok {
					d.log.InfoContext(ctx, "event chan closed")

					return
				}

				d.log.InfoContext(ctx, "receiving event", slog.Any("event", e))

				if e.Type != models.EventTypeDeleteSentReport {
					d.log.ErrorContext(
						ctx,
						"unexpected event type",
						slog.Any("event", e),
					)
				}

				d.delete(ctx)
			}
		}
	}()
}

// delete помечает итоговые сообщения, очищает удалённые записи и обрабатывает ожидающие удаления.
func (d *Deleter) delete(ctx context.Context) {
	d.markLastMsgAsDeletedWithoutDelete(ctx)
	d.clearDeletedMessages(ctx)
	d.log.InfoContext(ctx, "start deleting messages")

	var failed int

	err := d.repo.WithLockedMsgsToDelete(
		ctx,
		func(ctx context.Context, msg models.SentMessage) bool {
			markDeleted, terminalFailure := d.deleteOne(ctx, msg)
			if terminalFailure {
				failed++
			}

			return markDeleted
		},
	)
	if err != nil {
		d.log.ErrorContext(
			ctx,
			"failed to process messages to delete",
			slog.Any("err", err),
		)

		return
	}

	if failed != 0 {
		text := fmt.Sprintf(
			"⚠️ Окончательная ошибка очистки сообщений. Не удалено: %d.",
			failed,
		)
		if alertErr := d.alerter.Alert(ctx, text); alertErr != nil {
			d.log.ErrorContext(
				ctx,
				"failed to send cleanup notification",
				"reason",
				metrics.Reason(alertErr),
			)
		}
	}
}

// deleteOne выбирает адаптер доставки по типу чата и решает, помечать ли
// сообщение удалённым. Для неизвестного типа чата ненулевой MessageID
// выбирает Telegram, а заданный MessageIDStr выбирает Max; Max имеет
// приоритет, если заданы оба идентификатора. Сообщение помечается
// удалённым при успехе или окончательной ошибке. Ошибка становится окончательной,
// если сообщение отправлено не менее 48 часов назад или у него нет адаптера доставки.
func (d *Deleter) deleteOne(
	ctx context.Context,
	m models.SentMessage,
) (markDeleted, terminalFailure bool) {
	var del msgDeleter

	switch m.ChType {
	case models.ChatTypeMax:
		del = d.maxDel
	case models.ChatTypeTg:
		del = d.tgDel
	default:
		if m.MessageID != 0 {
			del = d.tgDel
		}

		if m.MessageIDStr != nil {
			del = d.maxDel
		}
	}

	// Без адаптера повторная попытка ничего не изменит.
	if del == nil {
		d.log.ErrorContext(
			ctx,
			"no delivery adapter for message",
			slog.Any("id", m.ID),
		)

		return true, true
	}

	if err := del.DeleteMsg(ctx, m); err != nil {
		d.log.ErrorContext(
			ctx,
			"failed to delete messages",
			slog.Any("err", err),
		)

		expired := time.Since(m.Time) >= 48*time.Hour

		return expired, expired
	}

	return true, false
}

// clearDeletedMessages физически удаляет из хранилища сообщения, уже отмеченные удалёнными.
func (d *Deleter) clearDeletedMessages(ctx context.Context) {
	d.log.InfoContext(ctx, "begin clear deleted messages")

	removed, err := d.repo.RemoveDeletedMessages(ctx)
	if err != nil {
		d.log.ErrorContext(
			ctx,
			"failed to clear deleted messages",
			slog.Any("err", err),
		)
	}

	d.log.InfoContext(
		ctx,
		"end clear deleted messages",
		slog.Any("removed", removed),
	)
}

// markLastMsgAsDeletedWithoutDelete помечает вчерашние итоговые сообщения удалёнными без вызова транспорта.
func (d *Deleter) markLastMsgAsDeletedWithoutDelete(ctx context.Context) {
	d.log.InfoContext(ctx, "begin mark last msg as deleted")

	err := d.repo.MarkEndOfDayMsgDeleted(ctx)
	if err != nil {
		d.log.ErrorContext(
			ctx,
			"mark last messages as deleted error",
			slog.Any("error", err),
		)
	}

	d.log.InfoContext(ctx, "end mark last msg as deleted")
}
