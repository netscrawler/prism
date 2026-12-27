package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/delivery/outcome"
	"prism/internal/delivery/smtp"
	"prism/internal/export/layout"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/shareddelivery"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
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
		models.NewArtifactData(layout.FormatText, "hi.txt", []byte("hi")),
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
			d := NewDispatcher(
				allowDelivery,
				fakeTg{},
				nil,
				fakeSMTP{err: tt.smtpErr},
				nil,
			)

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

	file := models.NewArtifactData(layout.FormatCSV, "a.csv", []byte("x"))

	m := models.NewMessage("r", []models.Data{file}, nil, rcpt)
	d := NewDispatcher(allowDelivery, nil, nil, nil, fakeMaxSender{
		msg: &models.SentMessage{MessageID: 7},
		err: errors.New("upload a.csv"),
	})

	sent, delivered, err := d.Send(context.Background(), m)
	if err == nil || delivered != 0 || len(sent) != 1 {
		t.Fatalf("delivered=%d err=%v sent=%d", delivered, err, len(sent))
	}
}

type recordedTelegram struct {
	TgSender

	addresses []models.TgChat
	texts     []string
	documents []models.Data
	albums    [][]models.Data
	albumErrs []error
}

func (s *recordedTelegram) SendText(
	_ context.Context,
	address models.TgChat,
	text string,
) (*models.SentMessage, error) {
	s.addresses = append(s.addresses, address)
	s.texts = append(s.texts, text)

	return &models.SentMessage{MessageID: 1}, nil
}

func (s *recordedTelegram) SendDocument(
	_ context.Context,
	_ models.TgChat,
	files []models.Data,
) ([]models.SentMessage, error) {
	s.documents = append(s.documents, files...)

	return []models.SentMessage{{MessageID: 2}}, nil
}

func (s *recordedTelegram) SendMedia(
	_ context.Context,
	_ models.TgChat,
	files []models.Data,
) ([]models.SentMessage, error) {
	s.albums = append(s.albums, files)
	if index := len(s.albums) - 1; index < len(s.albumErrs) {
		return nil, s.albumErrs[index]
	}

	return []models.SentMessage{{MessageID: 3}}, nil
}

type recordedMax struct {
	MaxSender

	texts     []string
	documents []models.Data
	albums    [][]models.Data
}

func (s *recordedMax) SendText(
	_ context.Context,
	_ models.MaxChat,
	text string,
) (*models.SentMessage, error) {
	s.texts = append(s.texts, text)

	return &models.SentMessage{}, nil
}

func (s *recordedMax) SendDocument(
	_ context.Context,
	_ models.MaxChat,
	files []models.Data,
) (*models.SentMessage, error) {
	s.documents = append(s.documents, files...)

	return &models.SentMessage{}, nil
}

func (s *recordedMax) SendMedia(
	_ context.Context,
	_ models.MaxChat,
	files []models.Data,
) (*models.SentMessage, error) {
	s.albums = append(s.albums, files)

	return &models.SentMessage{}, nil
}

type recordedSMB map[string]string

func (s recordedSMB) Upload(
	_ context.Context,
	_ string,
	file models.Data,
) error {
	s[strings.ToLower(file.FileName)] = file.Data.String()

	return nil
}

type recordedSMTP struct{ mail smtp.Mail }

func (s *recordedSMTP) Send(_ context.Context, mail smtp.Mail) error {
	s.mail = mail

	return nil
}

func TestSendAlertUsesTextForSupportedChannels(t *testing.T) {
	tg, maxChat, mail := &recordedTelegram{}, &recordedMax{}, &recordedSMTP{}
	d := NewDispatcher(allowDelivery, tg, nil, mail, maxChat)

	const text = "Отчёт <заказы>\nКод ошибки: run_failed"

	require.NoError(t, d.SendAlert(t.Context(), models.Recipient{
		Type: models.TelegramRecipient,
		Chat: &models.Chat{ChatID: 1, ChType: models.ChatTypeTg},
	}, text))
	require.NoError(t, d.SendAlert(t.Context(), models.Recipient{
		Type: models.MaxRecipient,
		Chat: &models.Chat{ChatID: 2, ChType: models.ChatTypeMax},
	}, text))
	require.NoError(t, d.SendAlert(t.Context(), models.Recipient{
		Type: models.EmailRecipient,
		Email: &models.EmailTemplate{
			Dest:    []string{"ops@example.test"},
			Copy:    []string{"backup@example.test"},
			Subject: "Report template",
		},
	}, text))

	require.Equal(
		t,
		[]string{"Отчёт &lt;заказы&gt;\nКод ошибки: run_failed"},
		tg.texts,
	)
	require.Equal(t, tg.texts, maxChat.texts)
	require.Equal(t, []string{"ops@example.test"}, mail.mail.Recipients)
	require.Equal(t, []string{"backup@example.test"}, mail.mail.Copy)
	require.Equal(t, text, mail.mail.Body)
	require.Empty(t, mail.mail.Attachments)
	require.Error(
		t,
		d.SendAlert(
			t.Context(),
			models.Recipient{Type: models.SambaRecipient},
			text,
		),
	)
}

func TestDispatcherV2Artifacts(t *testing.T) {
	t.Parallel()

	data := make([]models.Data, 0, 18)

	data = append(data,
		models.NewArtifactData(
			layout.FormatHTML,
			"report.html",
			[]byte("dashboard"),
		),
		models.NewArtifactData(
			layout.FormatText,
			"summary.txt",
			[]byte("<b>Сводка</b>"),
		),
		models.NewArtifactData(layout.FormatCSV, "report.csv", []byte("first")),
		models.NewArtifactData(
			layout.FormatCSV,
			"REPORT.CSV",
			[]byte("second"),
		),
		models.NewArtifactData(
			layout.FormatCSV,
			"report_2.csv",
			[]byte("third"),
		),
	)

	for i := range 12 {
		name := fmt.Sprintf("page-%02d.png", max(i, 1))

		data = append(
			data,
			models.NewArtifactData(
				layout.FormatPNG,
				name,
				fmt.Appendf(nil, "page %d", i),
			),
		)
	}

	telegram, maxChat := &recordedTelegram{}, &recordedMax{}
	smb, email := make(recordedSMB), &recordedSMTP{}
	message := models.NewMessage(
		"r",
		data,
		map[string]any{"period": "за день"},
		models.Recipient{
			Type: models.TelegramRecipient,
			Chat: &models.Chat{ChatID: 1, ChType: models.ChatTypeTg},
		},
		models.Recipient{
			Type: models.MaxRecipient,
			Chat: &models.Chat{ChatID: 2, ChType: models.ChatTypeMax},
		},
		models.Recipient{
			Type:       models.SambaRecipient,
			RemotePath: new("reports"),
		},
		models.Recipient{
			Type: models.EmailRecipient,
			Email: &models.EmailTemplate{
				Body: new(`Отчёт {{ index (index . 0) "period" }}`),
			},
		},
	)
	dispatcher := NewDispatcher(allowDelivery, telegram, smb, email, maxChat)
	_, delivered, err := dispatcher.Send(t.Context(), message)

	require.NoError(t, err)
	require.Equal(t, 4, delivered)
	require.Equal(t, []string{"<b>Сводка</b>"}, telegram.texts)
	require.Equal(t, telegram.texts, maxChat.texts)
	require.Len(t, telegram.documents, 3)
	require.Equal(t, telegram.documents, maxChat.documents)
	require.Len(t, telegram.albums, 2)
	require.Len(t, telegram.albums[0], 10)
	require.Len(t, telegram.albums[1], 2)
	require.Len(t, maxChat.albums, 2)
	require.Len(t, maxChat.albums[0], 10)
	require.Len(t, maxChat.albums[1], 2)
	require.Equal(t, "page-01.png", telegram.albums[0][0].FileName)
	require.Equal(t, "page-01_2.png", telegram.albums[0][1].FileName)
	require.Equal(t, "page-01.png", maxChat.albums[0][1].FileName)
	require.Equal(t, "page-01.png", message.Images[1].FileName)
	require.Equal(t, "dashboard", data[0].Data.String())

	require.Len(t, smb, 16)
	require.Equal(t, "first", smb["report.csv"])
	require.Equal(t, "second", smb["report_3.csv"])
	require.Equal(t, "third", smb["report_2.csv"])
	require.Equal(t, "page 0", smb["page-01.png"])
	require.Equal(t, "page 1", smb["page-01_2.png"])
	require.Equal(t, "<b>Сводка</b>", smb["summary.txt"])
	require.NotContains(t, smb, "report.html")

	require.Equal(t, "Отчёт за день", email.mail.Body)
	require.Len(t, email.mail.Attachments, 16)
	require.Equal(t, "summary.txt", email.mail.Attachments[15].Name)
	require.Equal(t, "<b>Сводка</b>", email.mail.Attachments[15].File.String())

	for _, attachment := range email.mail.Attachments {
		require.NotEqual(t, "report.html", attachment.Name)
	}
}

func TestDispatcherKeepsSuccessfulTelegramAlbumAfterErrors(t *testing.T) {
	t.Parallel()

	first, second := errors.New("first album"), errors.New("second album")
	telegram := &recordedTelegram{albumErrs: []error{first, second}}
	data := make([]models.Data, 21)

	for i := range data {
		data[i] = models.NewArtifactData(
			layout.FormatPNG,
			fmt.Sprintf("page-%02d.png", i),
			[]byte("page"),
		)
	}

	message := models.NewMessage("r", data, nil, models.Recipient{
		Type: models.TelegramRecipient,
		Chat: &models.Chat{
			ChatID: 1,
			ChType: models.ChatTypeTg,
		},
		NeedDeleteAfterEndOfDay: true,
	})
	sent, delivered, err := NewDispatcher(
		allowDelivery,
		telegram,
		nil,
		nil,
		nil,
	).Send(t.Context(), message)

	require.ErrorIs(t, err, first)
	require.ErrorIs(t, err, second)
	require.Zero(t, delivered)
	require.Equal(t, []models.SentMessage{{MessageID: 3}}, sent)
	require.Len(t, telegram.albums, 3)
	require.Len(t, telegram.albums[2], 1)
}

// TestDispatcherSendRecipientMetrics проверяет метки метрики для каждого канала и результата доставки.
func TestDispatcherSendRecipientMetrics(t *testing.T) {
	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// rcpt задаёт получателя тестового сообщения.
		rcpt models.Recipient
		// smtpErr задаёт результат тестовой отправки по SMTP.
		smtpErr error
		// reason задаёт ожидаемую причину в метрике доставки.
		// status задаёт ожидаемый статус доставки.
		// channel задаёт ожидаемый канал доставки.
		channel, status, reason string
	}{
		{
			"tg nil chat",
			models.Recipient{Type: models.TelegramRecipient},
			nil,
			"tg", "failed", "other",
		},
		{
			"unsupported",
			models.Recipient{Type: "bogus"},
			nil,
			"unknown", "failed", "other",
		},
		{
			"smtp ok",
			models.Recipient{
				Type:  models.EmailRecipient,
				Email: &models.EmailTemplate{Dest: []string{"a@b.c"}},
			},
			nil,
			"smtp", "ok", "",
		},
		{
			"smtp acknowledgment lost",
			models.Recipient{
				Type:  models.EmailRecipient,
				Email: &models.EmailTemplate{Dest: []string{"a@b.c"}},
			},
			outcome.MarkUnknown(context.DeadlineExceeded),
			"smtp", "unknown", "timeout",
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
			d := NewDispatcher(
				allowDelivery,
				fakeTg{},
				nil,
				fakeSMTP{err: tt.smtpErr},
				nil,
			)

			_, _, _ = d.Send(context.Background(), m)

			if got := testutil.ToFloat64(c) - before; got != 1 {
				t.Fatalf("delta=%v, want 1", got)
			}
		})
	}
}

func allowDelivery(context.Context, models.Recipient) error { return nil }

func TestDispatchChecksOriginalChatForReportsAndAlerts(t *testing.T) {
	const id int64 = -1009007199254740993

	denied := errors.New("bot left")
	tg, maxChat := &recordedTelegram{}, &recordedMax{}
	platform := models.ChatTypeTg
	check := func(_ context.Context, r models.Recipient) error {
		channel, chatID := r.Chat.ChType, r.Chat.ChatID
		require.Equal(t, id, chatID)

		if channel == platform {
			return denied
		}

		return nil
	}
	d := NewDispatcher(check, tg, nil, nil, maxChat)
	msg := alertMessage("report")

	msg.Recipients = []models.Recipient{
		{
			Type: models.TelegramRecipient,
			Chat: &models.Chat{
				ChatID:   id,
				ChType:   models.ChatTypeTg,
				IsActive: true,
				Type:     "private",
			},
		},
		{
			Type: models.MaxRecipient,
			Chat: &models.Chat{
				ChatID:   id,
				ChType:   models.ChatTypeMax,
				IsActive: true,
			},
		},
	}

	for i, r := range msg.Recipients {
		platform = r.Chat.ChType

		_, delivered, err := d.Send(t.Context(), msg)
		require.ErrorIs(t, err, denied)
		require.Equal(t, 1, delivered)
		require.ErrorIs(
			t,
			d.SendAlert(t.Context(), msg.Recipients[i], "alert"),
			denied,
		)
	}

	require.Equal(t, []string{"report"}, tg.texts)
	require.Equal(t, []string{"report"}, maxChat.texts)

	msg.Recipients = msg.Recipients[:1]
	msg.Recipients[0].Chat.ChatID = 42
	msg.AuthorChatID = new(int64(42))

	_, delivered, err := d.Send(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, 1, delivered)
}

func TestPostgresDeliveryAvailability(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	actor, chat, recipient := uuid.New(), uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{AccountID: actor})
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'admin','Admin','local','admin','unused')`, actor)
	exec(`insert into chats(public_id,chat_id,type,ch_type,membership,is_active)
 values ($1,-10,'supergroup','tg','member',true)`, chat)
	exec(`insert into recipients(public_id,name,chat_id,thread_id,type)
 select $1,'Team',id,8,'tg' from chats where public_id=$2`, recipient, chat)

	store := shareddelivery.NewStore(pool)
	tg := &recordedTelegram{}
	d := NewDispatcher(store.CheckDelivery, tg, nil, nil, nil)
	r := models.Recipient{
		Type:     models.TelegramRecipient,
		Chat:     &models.Chat{ChatID: -10, ChType: "tg"},
		ThreadID: new(8),
	}
	check := func(reason string) {
		t.Helper()

		choices, _, err := store.ListForPurpose(
			ctx,
			shareddelivery.Recipient,
			"",
			10,
			0,
			true,
		)
		require.NoError(t, err)
		require.Len(t, choices, 1)

		item, _, err := store.Get(ctx, shareddelivery.Recipient, recipient)
		require.NoError(t, err)
		require.Equal(t, item.DeliveryIssue, choices[0].DeliveryIssue)
		require.Equal(t, reason == "", *choices[0].Available)

		tg.addresses = nil

		msg := alertMessage("report")

		msg.Recipients = []models.Recipient{r}

		_, delivered, reportErr := d.Send(ctx, msg)
		alertErr := d.SendAlert(ctx, r, "alert")

		if reason != "" {
			require.Equal(
				t,
				&shareddelivery.DeliveryIssue{Reason: reason, ChatID: chat},
				item.DeliveryIssue,
			)
			require.ErrorContains(t, reportErr, reason)
			require.ErrorContains(t, alertErr, reason)
			require.Zero(t, delivered)
			require.Empty(t, tg.addresses)

			return
		}

		require.Nil(t, item.DeliveryIssue)
		require.NoError(t, reportErr)
		require.NoError(t, alertErr)
		require.Equal(t, 1, delivered)

		address := models.TgChat{ChatID: -10, ThreadID: deRef(r.ThreadID, 0)}
		require.Equal(t, []models.TgChat{address, address}, tg.addresses)
	}
	check("channel_disabled")
	exec(`insert into integration_settings(channel,active,pending)
 values ('telegram','{"enabled":true,"bot_id":"101"}','{"enabled":false}')`)
	check("")
	exec(
		`insert into telegram_topics(chat_id,thread_id,closed) select id,8,true from chats`,
	)
	check("topic_closed")
	exec(`update telegram_topics set closed=false`)
	check("")
	exec(`update chats set membership='unknown'`)
	check("membership_unknown")
	exec(`update chats set membership='left'`)
	check("bot_left")
	exec(`update chats set membership='member',is_active=false`)
	check("chat_disabled")
	exec(
		`update chats set is_active=true;update integration_settings set error_code='check_failed'`,
	)
	check("channel_disabled")
	exec(
		`update integration_settings set error_code='',active='{"enabled":true,"bot_id":"102"}'; update telegram_topics set closed=true`,
	)

	for _, thread := range []*int{new(0), nil} {
		r.ThreadID = thread
		exec(`update recipients set thread_id=$1`, thread)
		check("")
	}
}

// @C08 №039.
func TestPersonalEmailDoesNotUseReportTemplate(t *testing.T) {
	sender := &recordedSMTP{}
	dispatcher := NewDispatcher(allowDelivery, nil, nil, sender, nil)
	recipient := &models.EmailTemplate{
		Dest:    []string{"viewer@example.test"},
		Subject: "{{ now }}",
		Body:    new("report body"),
	}
	msg := &models.Message{
		PersonalEmail: true,
		Recipients: []models.Recipient{
			{Type: models.EmailRecipient, Email: recipient},
		},
		Files: []models.Data{
			models.NewArtifactData(
				layout.FormatHTML,
				"report.html",
				[]byte("<p>result</p>"),
			),
		},
	}

	recipient.Copy = []string{"report@example.test"}

	_, delivered, err := dispatcher.Send(t.Context(), msg)
	require.Error(t, err)
	require.Zero(t, delivered)
	require.Empty(t, sender.mail)

	recipient.Copy = nil
	_, delivered, err = dispatcher.Send(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, 1, delivered)
	require.Empty(t, sender.mail.Body)
	require.Equal(t, recipient.Subject, sender.mail.Subject)
	require.Len(t, sender.mail.Attachments, 1)
	require.Equal(t, "<p>result</p>", sender.mail.Attachments[0].File.String())
}
