package delivery

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"support_bot/internal/delivery/smtp"
	"support_bot/internal/metrics"
	"support_bot/internal/models"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// fakeTg имитирует отправку сообщений Telegram в тестах.
type fakeTg struct {
	// TgSender предоставляет остальные методы тестового интерфейса.
	TgSender
}

// SendText возвращает тестовый идентификатор отправленного сообщения.
func (fakeTg) SendText(
	context.Context,
	models.TgChat,
	string,
) (*models.SentMessage, error) {
	return &models.SentMessage{MessageID: 1}, nil
}

// fakeSMTP имитирует отправку писем в тестах.
type fakeSMTP struct {
	// err задаёт ошибку, возвращаемую тестовой реализацией.
	err error
}

// Send возвращает заданную ошибку тестового SMTP-отправителя.
func (f fakeSMTP) Send(context.Context, smtp.Mail) error { return f.err }

// TestDispatcherSendDelivered проверяет подсчёт успешных доставок и объединение ошибок получателей.
func TestDispatcherSendDelivered(t *testing.T) {
	tg := models.Recipient{
		Type: models.TelegramRecipient,
		Chat: &models.Chat{
			ChatID: 1,
			ChType: models.ChatTypeTg,
		},
		NeedDeleteAfterEndOfDay: true,
	}
	mail := models.Recipient{
		Type:  models.EmailRecipient,
		Email: &models.EmailTemplate{Dest: []string{"a@b.c"}},
	}
	text := []models.Data{
		{Data: bytes.NewBufferString("hi"), Type: models.SendTextKind},
	}

	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// rcpts задаёт получателей тестового сообщения.
		rcpts []models.Recipient
		// smtpErr задаёт ошибку тестового SMTP-отправителя.
		smtpErr error
		// delivered задаёт ожидаемое число успешных доставок.
		delivered int
		// wantErr задаёт ожидаемую ошибку.
		wantErr bool
		// wantSent задаёт ожидаемые сведения об отправленных сообщениях.
		wantSent int
	}{
		{
			"tg ok, email fails",
			[]models.Recipient{tg, mail},
			errors.New("boom"),
			1,
			true,
			1,
		},
		{"both ok", []models.Recipient{tg, mail}, nil, 2, false, 1},
		{
			"unsupported type",
			[]models.Recipient{{Type: "bogus"}},
			nil,
			0,
			true,
			0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := models.NewMessage("r", text, nil, tt.rcpts...)
			d := NewDispatcher(fakeTg{}, nil, fakeSMTP{err: tt.smtpErr}, nil)

			sent, delivered, err := d.Send(context.Background(), m)
			if delivered != tt.delivered || (err != nil) != tt.wantErr ||
				len(sent) != tt.wantSent {
				t.Fatalf(
					"delivered=%d err=%v sent=%d",
					delivered,
					err,
					len(sent),
				)
			}
		})
	}
}

// fakeMaxSender имитирует отправку сообщений Max в тестах.
type fakeMaxSender struct {
	// MaxSender предоставляет остальные методы тестового отправителя.
	MaxSender

	// msg задаёт тестовое отправленное сообщение.
	msg *models.SentMessage
	// err задаёт ошибку, возвращаемую тестовой реализацией.
	err error
}

// SendDocument возвращает заданные сообщение и ошибку.
func (f fakeMaxSender) SendDocument(
	context.Context,
	models.MaxChat,
	[]models.Data,
) (*models.SentMessage, error) {
	return f.msg, f.err
}

// TestDispatcherSendMaxPartial проверяет сохранение частично отправленного сообщения Max для удаления.
func TestDispatcherSendMaxPartial(t *testing.T) {
	rcpt := models.Recipient{
		Type: models.MaxRecipient,
		Chat: &models.Chat{
			ChatID: 1,
			ChType: models.ChatTypeMax,
		},
		NeedDeleteAfterEndOfDay: true,
	}

	file, err := models.NewFileData(bytes.NewBufferString("x"), "a.txt")
	if err != nil {
		t.Fatal(err)
	}

	m := models.NewMessage("r", []models.Data{file}, nil, rcpt)
	d := NewDispatcher(nil, nil, nil, fakeMaxSender{
		msg: &models.SentMessage{MessageID: 7},
		err: errors.New("upload a.txt"),
	})

	sent, delivered, err := d.Send(context.Background(), m)
	if err == nil || delivered != 0 || len(sent) != 1 {
		t.Fatalf("delivered=%d err=%v sent=%d", delivered, err, len(sent))
	}
}

// TestDispatcherSendRecipientMetrics проверяет метки метрики для каждого канала и результата доставки.
func TestDispatcherSendRecipientMetrics(t *testing.T) {
	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// rcpt задаёт получателя тестового сообщения.
		rcpt models.Recipient
		// reason задаёт ожидаемую причину в метрике доставки.
		// status задаёт ожидаемый статус доставки.
		// channel задаёт ожидаемый канал доставки.
		channel, status, reason string
	}{
		{
			"tg nil chat",
			models.Recipient{Type: models.TelegramRecipient},
			"tg", "failed", "other",
		},
		{
			"unsupported",
			models.Recipient{Type: "bogus"},
			"unknown", "failed", "other",
		},
		{
			"smtp ok",
			models.Recipient{
				Type:  models.EmailRecipient,
				Email: &models.EmailTemplate{Dest: []string{"a@b.c"}},
			},
			"smtp", "ok", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := metrics.DeliveryRecipient.WithLabelValues(
				tt.channel,
				tt.status,
				tt.reason,
			)
			before := testutil.ToFloat64(c)

			m := models.NewMessage("r", nil, nil, tt.rcpt)
			d := NewDispatcher(fakeTg{}, nil, fakeSMTP{}, nil)

			_, _, _ = d.Send(context.Background(), m)

			if got := testutil.ToFloat64(c) - before; got != 1 {
				t.Fatalf("delta=%v, want 1", got)
			}
		})
	}
}
