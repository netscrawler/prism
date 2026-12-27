// Package telegram реализует доставку отчётов в Telegram.
package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"prism/internal/delivery/guard"
	"prism/internal/models"
	"prism/internal/pkg/retry"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"golang.org/x/time/rate"
)

// ChatAdaptor отправляет и удаляет сообщения через Telegram Bot API.
type ChatAdaptor struct {
	// bot обращается к Telegram Bot API.
	bot *telego.Bot
	// log записывает события и ошибки доставки.
	log *slog.Logger
	// rl ограничивает частоту запросов к API.
	rl *rate.Limiter

	// delays задаёт паузы между повторными попытками.
	delays retry.Delays
}

// NewChatAdaptor создаёт адаптер Telegram с лимитером и повторными попытками.
func NewChatAdaptor(
	bot *telego.Bot,
	delays retry.Delays,
	log *slog.Logger,
) *ChatAdaptor {
	l := log.With(slog.Any("module", "telegram_sender"))

	return &ChatAdaptor{
		bot: bot,
		rl:  rate.NewLimiter(rate.Limit(9), 5),

		log:    l,
		delays: delays,
	}
}

// reader возвращает функцию, отдающую на каждый вызов свежую копию d:
// bytes.Buffer опустошается при отправке, и на повторе файл ушёл бы пустым.
func reader(d models.Data) func() models.Data {
	raw := d.Data.Bytes()

	return func() models.Data {
		d.Data = bytes.NewBuffer(raw)

		return d
	}
}

// SendText отправляет текстовое сообщение получателю.
func (ca *ChatAdaptor) SendText(
	ctx context.Context,
	chat models.TgChat,
	msg string,
) (*models.SentMessage, error) {
	l := ca.log.With(
		slog.Group(
			"recipient",
			slog.Any("chat", chat.ChatID), slog.Any("thread id", chat.ThreadID),
		))

	l.InfoContext(ctx, "Start sending text message")

	var tgMsg *telego.Message

	err := ca.do(
		ctx,
		"telegram.SendText",
		func(ctx context.Context) (err error) {
			tgMsg, err = ca.bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:          telego.ChatID{ID: chat.ChatID},
				MessageThreadID: chat.ThreadID,
				Text:            msg,
				ParseMode:       telego.ModeHTML,
			})

			return checkMessage(tgMsg, err)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("error send text message: %w", err)
	}

	return models.NewFromTelego(tgMsg), nil
}

// SendMedia отправляет изображения получателю.
func (ca *ChatAdaptor) SendMedia(
	ctx context.Context,
	chat models.TgChat,
	imgs []models.Data,
) ([]models.SentMessage, error) {
	l := ca.log.With(
		slog.Group(
			"recipient",
			slog.Any("chat", chat.ChatID), slog.Any("thread id", chat.ThreadID),
		))

	l.InfoContext(ctx, "Start sending media")

	fresh := make([]func() models.Data, len(imgs))
	for i, img := range imgs {
		fresh[i] = reader(img)
	}

	var tgMsg []telego.Message

	err := ca.do(
		ctx,
		"telegram.SendMedia",
		func(ctx context.Context) (err error) {
			if len(fresh) == 1 {
				photo, photoErr := ca.bot.SendPhoto(
					ctx,
					&telego.SendPhotoParams{
						ChatID:          telego.ChatID{ID: chat.ChatID},
						MessageThreadID: chat.ThreadID,
						Photo:           telego.InputFile{File: fresh[0]()},
					},
				)
				if confirmErr := checkMessage(
					photo,
					photoErr,
				); confirmErr != nil {
					return confirmErr
				}

				tgMsg = []telego.Message{*photo}

				return nil
			}

			album := make([]telego.InputMedia, 0, len(fresh))
			for _, f := range fresh {
				album = append(album, &telego.InputMediaPhoto{
					Type:  telego.MediaTypePhoto,
					Media: telego.InputFile{File: f()},
				})
			}

			tgMsg, err = ca.bot.SendMediaGroup(
				ctx,
				&telego.SendMediaGroupParams{
					ChatID:          telego.ChatID{ID: chat.ChatID},
					MessageThreadID: chat.ThreadID,
					Media:           album,
				},
			)
			if err != nil {
				return err
			}

			if len(tgMsg) != len(fresh) ||
				slices.ContainsFunc(tgMsg, func(msg telego.Message) bool {
					return msg.MessageID == 0
				}) {
				return errors.New(
					"response from Telegram does not confirm the entire album",
				)
			}

			return nil
		},
	)
	if err != nil {
		l.ErrorContext(ctx, "Error send media", slog.Any("error", err))

		return nil, err
	}

	l.InfoContext(ctx, "Successfully send media")

	return models.NewFromTelegoMany(tgMsg), nil
}

// SendDocument отправляет документы получателю.
func (ca *ChatAdaptor) SendDocument(
	ctx context.Context,
	chat models.TgChat,
	doc []models.Data,
) ([]models.SentMessage, error) {
	l := ca.log.With(
		slog.Group(
			"recipient",
			slog.Any("chat", chat.ChatID), slog.Any("thread id", chat.ThreadID),
		))

	l.InfoContext(ctx, "Start sending document")

	var retErr error

	var retMsg []models.SentMessage

	for _, f := range doc {
		fresh := reader(f)

		var tgMsg *telego.Message

		err := ca.do(
			ctx,
			"telegram.SendDocument",
			func(ctx context.Context) (err error) {
				tgMsg, err = ca.bot.SendDocument(
					ctx,
					&telego.SendDocumentParams{
						ChatID:          telego.ChatID{ID: chat.ChatID},
						MessageThreadID: chat.ThreadID,
						Document:        telego.InputFile{File: fresh()},
					},
				)

				return checkMessage(tgMsg, err)
			},
		)
		if err != nil {
			l.ErrorContext(
				ctx,
				"Error send document",
				slog.Any("error", err),
				slog.Any("document_name", f.FileName),
			)

			retErr = errors.Join(retErr, err)

			continue
		}

		retMsg = append(retMsg, *models.NewFromTelego(tgMsg))

		l.InfoContext(
			ctx,
			"Successfully send document",
			slog.Any("document_name", f.FileName),
		)
	}

	return retMsg, retErr
}

func checkMessage(msg *telego.Message, err error) error {
	if err == nil && (msg == nil || msg.MessageID == 0) {
		return errors.New("response from Telegram has no message ID")
	}

	return err
}

// DeleteMsg удаляет ранее отправленное сообщение.
func (ca *ChatAdaptor) DeleteMsg(
	ctx context.Context,
	message models.SentMessage,
) error {
	return ca.do(ctx, "telegram.DeleteMsg", func(ctx context.Context) error {
		err := ca.bot.DeleteMessage(ctx, &telego.DeleteMessageParams{
			MessageID: message.MessageID,
			ChatID:    telego.ChatID{ID: message.ChatID},
		})
		if apiErr, ok := errors.AsType[*telegoapi.Error](err); ok &&
			apiErr.ErrorCode == 400 && strings.Contains(apiErr.Description, "message to delete not found") {
			return nil
		}

		return err
	})
}

// do прогоняет вызов API через retry.Do; лимитер ждётся на каждую попытку.
func (ca *ChatAdaptor) do(
	ctx context.Context,
	op string,
	call func(context.Context) error,
) error {
	if ca.bot == nil {
		return errors.New("telegram integration disabled")
	}

	return retry.Do(
		ctx,
		ca.delays,
		ca.log,
		op,
		func(ctx context.Context) error {
			if _, denied := guard.Outcome(ctx); denied != nil {
				return retry.Permanent(denied)
			}

			if err := ca.rl.Wait(ctx); err != nil {
				return retry.Permanent(err)
			}

			return guard.Attempt(ctx, true, func(ctx context.Context) error {
				return classify(call(ctx))
			})
		},
	)
}
