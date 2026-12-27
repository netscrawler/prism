// Package delivery направляет готовые отчёты в выбранные каналы доставки.
package delivery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"path"
	"slices"
	"strings"

	"prism/internal/delivery/guard"
	"prism/internal/delivery/intent"
	"prism/internal/delivery/outcome"
	"prism/internal/delivery/smtp"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/pkg/logger"
	"prism/internal/pkg/text"

	"github.com/google/uuid"
)

const (
	maxAlbumSize = 10
)

var (
	// errEmptyRecipient сообщает об отсутствии адресата или пути доставки.
	errEmptyRecipient = errors.New("empty recipient")
	// errInvalidChatRecipient сообщает о несовместимом типе чата и получателя.
	errInvalidChatRecipient = errors.New("invalid recipient")
)

// TgSender задаёт операции отправки текста и файлов в Telegram.
type TgSender interface {
	// SendText отправляет обычный текст в чат Telegram.
	SendText(
		ctx context.Context,
		rcpt models.TgChat,
		s string,
	) (*models.SentMessage, error)
	// SendDocument отправляет файлы в чат Telegram.
	SendDocument(
		ctx context.Context,
		rcpt models.TgChat,
		model []models.Data,
	) ([]models.SentMessage, error)
	// SendMedia отправляет изображения в чат Telegram.
	SendMedia(
		ctx context.Context,
		rcpt models.TgChat,
		model []models.Data,
	) ([]models.SentMessage, error)
}

// SmbSender задаёт операцию загрузки файла в папку SMB.
type SmbSender interface {
	// Upload записывает файл в удалённую папку SMB.
	Upload(ctx context.Context, remote string, data models.Data) error
}

// SMTPSender задаёт операцию отправки письма с отчётом.
type SMTPSender interface {
	// Send отправляет письмо через SMTP.
	Send(ctx context.Context, mail smtp.Mail) error
}

// MaxSender задаёт операции отправки текста и файлов в Max.
type MaxSender interface {
	// SendText отправляет текст в чат Max.
	SendText(
		ctx context.Context,
		rcpt models.MaxChat,
		s string,
	) (*models.SentMessage, error)
	// SendDocument отправляет документы в чат Max.
	SendDocument(
		ctx context.Context,
		rcpt models.MaxChat,
		model []models.Data,
	) (*models.SentMessage, error)
	// SendMedia отправляет изображения в чат Max.
	SendMedia(
		ctx context.Context,
		rcpt models.MaxChat,
		model []models.Data,
	) (*models.SentMessage, error)
}

// Dispatcher отправляет подготовленный отчёт всем указанным получателям.
type Dispatcher struct {
	checkDelivery func(context.Context, models.Recipient) error
	// tg отправляет сообщения в Telegram.
	tg TgSender
	// smb загружает файлы в папки SMB.
	smb SmbSender
	// smtp отправляет письма.
	smtp SMTPSender
	// max отправляет сообщения в Max.
	max MaxSender
}

// NewDispatcher создаёт диспетчер с отправителями для каждого канала.
func NewDispatcher(
	checkDelivery func(context.Context, models.Recipient) error,
	tg TgSender,
	smb SmbSender,
	smtpSender SMTPSender,
	maxSender MaxSender,
) *Dispatcher {
	return &Dispatcher{checkDelivery, tg, smb, smtpSender, maxSender}
}

// TgText отправляет служебный текст в Telegram-чат.
func (d *Dispatcher) TgText(
	ctx context.Context,
	chatID int64,
	msg string,
) error {
	_, err := d.tg.SendText(ctx, models.TgChat{ChatID: chatID}, msg)

	return err
}

// SendAlert отправляет служебный текст через Telegram, Max или SMTP.
func (d *Dispatcher) SendAlert(
	ctx context.Context,
	recipient models.Recipient,
	alert string,
) error {
	ctx = logger.WithoutLogs(ctx)

	switch recipient.Type {
	case models.EmailRecipient:
		if recipient.Email == nil {
			return errEmptyRecipient
		}

		if err := d.checkDelivery(ctx, recipient); err != nil {
			return err
		}

		return d.smtp.Send(ctx, smtp.Mail{
			Recipients: recipient.Email.Dest,
			Copy:       recipient.Email.Copy,
			Subject:    "Уведомление об отчёте",
			Body:       alert,
		})

	case models.TelegramRecipient:
		_, err := d.sendTg(ctx, alertMessage(alert), recipient)

		return err

	case models.MaxRecipient:
		_, err := d.sendMax(ctx, alertMessage(alert), recipient)

		return err

	default:
		return errInvalidChatRecipient
	}
}

// Send отправляет содержимое отчёта всем получателям, возвращает успешно доставленные сообщения, число доставок и объединённые ошибки.
func (d *Dispatcher) Send(ctx context.Context, m *models.Message) (
	sentMsg []models.SentMessage, delivered int, sendErr error,
) {
	for i, r := range m.Recipients {
		ctxRecipient := intent.WithRecipient(ctx, i, r)

		var (
			err     error
			channel string
		)

		switch r.Type {
		case models.TelegramRecipient:
			channel = "tg"

			var msg []models.SentMessage

			msg, err = d.sendTg(ctxRecipient, m, r)
			if r.NeedDeleteAfterEndOfDay {
				sentMsg = append(sentMsg, msg...)
			}

		case models.EmailRecipient:
			channel = "smtp"

			ctxRecipient, err = d.deliveryContext(ctxRecipient, r, m)
			if err == nil {
				err = sendSMTP(ctxRecipient, m, d.smtp, r)
			}

		case models.SambaRecipient:
			channel = "smb"

			ctxRecipient, err = d.deliveryContext(ctxRecipient, r, m)
			if err == nil {
				err = sendSMB(ctxRecipient, m, d.smb, r)
			}

		case models.MaxRecipient:
			channel = "max"

			var msg []models.SentMessage

			msg, err = d.sendMax(ctxRecipient, m, r)
			// частично отправленное сообщение нужно удалить в конце дня даже при ошибке
			if r.NeedDeleteAfterEndOfDay {
				sentMsg = append(sentMsg, msg...)
			}

		default:
			channel = "unknown"
			err = fmt.Errorf("unsupported recipient type: %s", r.Type)
		}

		status := "ok"
		if err == nil {
			delivered++
		} else {
			status = "failed"
			if outcome.Of(err) == outcome.Unknown {
				status = "unknown"
			}

			sendErr = errors.Join(sendErr, err)
		}

		metrics.DeliveryRecipient.WithLabelValues(channel, status, metrics.Reason(err)).
			Inc()

		if blocked := intent.Blocked(ctx); blocked != nil {
			sendErr = errors.Join(sendErr, blocked)

			break
		}
	}

	return sentMsg, delivered, sendErr
}

// deliveryContext проверяет адрес из снимка и повторяет проверку перед сетевыми попытками.
func (d *Dispatcher) deliveryContext(
	ctx context.Context,
	r models.Recipient,
	m *models.Message,
) (context.Context, error) {
	check := func(ctx context.Context) error { return d.checkDelivery(ctx, r) }
	if err := check(ctx); err != nil {
		return ctx, intent.Track(
			ctx,
			slices.Concat(m.Text, m.Files, m.Images),
			func(context.Context) ([]string, error) { return nil, err },
		)
	}

	return guard.WithChatCheck(ctx, check), nil
}

// sendTg отправляет текст и вложения Telegram-получателю после проверки типа чата.
func (d *Dispatcher) sendTg(
	ctx context.Context,
	m *models.Message,
	r models.Recipient,
) ([]models.SentMessage, error) {
	if r.Chat == nil {
		return nil, errEmptyRecipient
	}

	if r.Chat.ChType != models.ChatTypeTg {
		return nil, fmt.Errorf(
			"%w: %s for recipient %s",
			errInvalidChatRecipient,
			r.Chat.ChType,
			r.Type,
		)
	}

	if m.AuthorChatID == nil || *m.AuthorChatID != r.Chat.ChatID {
		var err error

		ctx, err = d.deliveryContext(ctx, r, m)
		if err != nil {
			return nil, err
		}
	}

	rcpt := models.TgChat{ChatID: r.Chat.ChatID, ThreadID: deRef(r.ThreadID, 0)}

	var sendErr error

	var retMsg []models.SentMessage

	if m.Text != nil {
		for _, data := range m.Text {
			msg, err := intent.TrackMessage(
				ctx,
				[]models.Data{data},
				func(ctx context.Context) (*models.SentMessage, error) {
					return d.tg.SendText(ctx, rcpt, data.Data.String())
				},
			)
			if err != nil {
				sendErr = errors.Join(
					sendErr,
					fmt.Errorf("sending text: %w", err),
				)
			}

			if msg != nil {
				retMsg = append(retMsg, *msg)
			}
		}
	}

	for _, file := range m.Files {
		files := []models.Data{file}

		msg, err := intent.TrackMessages(
			ctx,
			files,
			func(ctx context.Context) ([]models.SentMessage, error) {
				return d.tg.SendDocument(ctx, rcpt, files)
			},
		)
		if err != nil {
			sendErr = errors.Join(
				sendErr,
				fmt.Errorf("sending document: %w", err),
			)
		}

		retMsg = append(retMsg, msg...)
	}

	for album := range slices.Chunk(m.Images, maxAlbumSize) {
		// Telegram связывает изображения с multipart-вложениями по имени.
		images := slices.Clone(album)
		uniqueArtifactNames(images, false)

		msg, err := intent.TrackMessages(
			ctx,
			images,
			func(ctx context.Context) ([]models.SentMessage, error) {
				return d.tg.SendMedia(ctx, rcpt, images)
			},
		)
		if err != nil {
			sendErr = errors.Join(sendErr, fmt.Errorf("sending media: %w", err))
		}

		retMsg = append(retMsg, msg...)
	}

	return retMsg, sendErr
}

func alertMessage(alert string) *models.Message {
	return &models.Message{
		Text: []models.Data{
			{Data: bytes.NewBufferString(html.EscapeString(alert))},
		},
	}
}

// sendMax отправляет текст и вложения получателю Max, сохраняя идентификаторы частично доставленных сообщений.
func (d *Dispatcher) sendMax(
	ctx context.Context,
	m *models.Message,
	r models.Recipient,
) ([]models.SentMessage, error) {
	if r.Chat == nil {
		return nil, errEmptyRecipient
	}

	if r.Chat.ChType != models.ChatTypeMax {
		return nil, fmt.Errorf(
			"%w: %s for recipient %s",
			errInvalidChatRecipient,
			r.Chat.ChType,
			r.Type,
		)
	}

	ctx, err := d.deliveryContext(ctx, r, m)
	if err != nil {
		return nil, err
	}

	rcpt := models.MaxChat{ChatID: r.Chat.ChatID}

	var sendErr error

	var retMsg []models.SentMessage

	if m.Text != nil {
		for _, data := range m.Text {
			msg, err := intent.TrackMessage(
				ctx,
				[]models.Data{data},
				func(ctx context.Context) (*models.SentMessage, error) {
					return d.max.SendText(ctx, rcpt, data.Data.String())
				},
			)
			if err != nil {
				sendErr = errors.Join(
					sendErr,
					fmt.Errorf("sending text: %w", err),
				)
			}

			if msg != nil {
				retMsg = append(retMsg, *msg)
			}
		}
	}

	if m.Files != nil {
		msg, err := d.max.SendDocument(ctx, rcpt, m.Files)
		if err != nil {
			sendErr = errors.Join(
				sendErr,
				fmt.Errorf("sending document: %w", err),
			)
		}

		if msg != nil {
			retMsg = append(retMsg, *msg)
		}
	}

	for album := range slices.Chunk(m.Images, maxAlbumSize) {
		msg, err := d.max.SendMedia(ctx, rcpt, album)
		if err != nil {
			sendErr = errors.Join(sendErr, fmt.Errorf("sending media: %w", err))
		}

		if msg != nil {
			retMsg = append(retMsg, *msg)
		}
	}

	return retMsg, sendErr
}

// sendSMB загружает вложения в указанную папку SMB.
func sendSMB(
	ctx context.Context,
	m *models.Message,
	sender SmbSender,
	r models.Recipient,
) error {
	var sendErr error

	rcpt := r.RemotePath
	if rcpt == nil {
		return errEmptyRecipient
	}

	if *rcpt == "" {
		return errEmptyRecipient
	}

	files := reportAttachments(m)
	uniqueArtifactNames(files, true)

	for _, f := range files {
		err := intent.Track(
			ctx,
			[]models.Data{f},
			func(ctx context.Context) ([]string, error) {
				if err := sender.Upload(ctx, *rcpt, f); err != nil {
					return nil, err
				}

				return []string{path.Join(*rcpt, f.FileName)}, nil
			},
		)
		if err != nil {
			sendErr = errors.Join(sendErr, err)
		}
	}

	return sendErr
}

// sendSMTP формирует письмо из отчёта и отправляет его получателю.
func sendSMTP(
	ctx context.Context,
	m *models.Message,
	sender SMTPSender,
	r models.Recipient,
) error {
	rcpt := r.Email
	if rcpt == nil {
		return errEmptyRecipient
	}

	files := reportAttachments(m)

	var mail smtp.Mail

	if m.PersonalEmail {
		if len(rcpt.Dest) != 1 || len(rcpt.Copy) > 0 || len(files) == 0 {
			return errEmptyRecipient
		}

		mail = smtp.Mail{Recipients: rcpt.Dest, Subject: rcpt.Subject}

		uniqueArtifactNames(files, true)
	} else {
		mail = reportMail(rcpt, m.Meta)
	}

	for _, f := range files {
		mail.Attachments = append(mail.Attachments, smtp.Attachment{
			File: f.Data,
			Name: f.FileName,
		})
	}

	mail.MessageID = uuid.NewString() + "@prism"

	return intent.Track(
		ctx,
		files,
		func(ctx context.Context) ([]string, error) {
			if err := sender.Send(ctx, mail); err != nil {
				return nil, err
			}

			return []string{mail.MessageID}, nil
		},
	)
}

func reportMail(rcpt *models.EmailTemplate, meta map[string]any) smtp.Mail {
	subj, err := text.ExecuteTemplate(rcpt.Subject, meta)
	if err != nil {
		subj = rcpt.Subject
	}

	body, err := text.ExecuteTemplate(deRef(rcpt.Body, ""), meta)
	if err != nil {
		slog.Default().Error("email body template", slog.Any("error", err))

		body = deRef(rcpt.Body, "")
	}

	return smtp.Mail{
		Recipients: rcpt.Dest,
		Copy:       rcpt.Copy,
		Subject:    subj,
		Body:       body,
	}
}

func reportAttachments(m *models.Message) []models.Data {
	return slices.Concat(m.Files, m.Images, m.Text)
}

func uniqueArtifactNames(files []models.Data, ignoreCase bool) {
	key := func(name string) string {
		if ignoreCase {
			return strings.ToUpper(name)
		}

		return name
	}

	reserved := make(map[string]bool, len(files))
	used := make(map[string]int, len(files))

	for _, f := range files {
		name := key(f.FileName)

		reserved[name] = true
	}

	for i, f := range files {
		name := key(f.FileName)
		if used[name] == 0 {
			used[name] = 1

			continue
		}

		ext := path.Ext(f.FileName)
		base := strings.TrimSuffix(f.FileName, ext)

		for suffix := used[name] + 1; ; suffix++ {
			candidate := fmt.Sprintf("%s_%d%s", base, suffix, ext)
			candidateKey := key(candidate)

			if !reserved[candidateKey] {
				files[i].FileName = candidate
				reserved[candidateKey] = true
				used[name] = suffix

				break
			}
		}
	}
}

// deRef возвращает значение указателя либо значение по умолчанию для nil.
func deRef[T any](t *T, els T) T {
	if t == nil {
		return els
	}

	return *t
}
