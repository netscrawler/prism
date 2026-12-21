package tgbot

import (
	"context"
	"encoding/json"
	"path"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/shareddelivery"
	"prism/internal/testpostgres"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"
	"prism/internal/tg_bot/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	th "github.com/mymmrac/telego/telegohandler"
	"github.com/stretchr/testify/require"
)

const (
	deliveryTelegramID = 123
)

type deliveryBotTest struct {
	pool     *pgxpool.Pool
	actorID  uuid.UUID
	send     func(telego.Update)
	callback func(string)
	screen   *telego.EditMessageTextParams
}

func newDeliveryBotTest(t *testing.T) deliveryBotTest {
	t.Helper()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	actorID := uuid.New()
	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, source, role, permissions, telegram_id)
		values ($1, 'editor', 'local', 'editor', '{manage_delivery}', $2)
	`, actorID, int64(deliveryTelegramID))
	require.NoError(t, err)

	screen := &telego.EditMessageTextParams{}
	caller := testAPICaller(
		func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			result := json.RawMessage(`{}`)
			switch path.Base(url) {
			case "editMessageText":
				*screen = telego.EditMessageTextParams{}
				require.NoError(t, json.Unmarshal(data.BodyRaw, screen))

			case "answerCallbackQuery":
				result = json.RawMessage(`true`)
			}

			return &ta.Response{Ok: true, Result: result}, nil
		},
	)
	bot, err := telego.NewBot(
		"1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc",
		telego.WithAPICaller(caller),
	)
	require.NoError(t, err)

	bh, err := th.NewBotHandler(bot, make(chan telego.Update))
	require.NoError(t, err)

	sessions := auth.NewSessions(pool)
	delivery := service.NewDelivery(
		shareddelivery.NewStore(pool),
		sessions.TelegramPrincipal,
	)
	admin := handlers.NewAdminHandler(bot, delivery, nil)
	user := handlers.NewUserHandler(bot, nil)
	NewRouter(
		bh,
		admin,
		user,
		middlewares.NewMw(sessions.TelegramPrincipal),
		sessions,
		nil,
		shareddelivery.NewStore(pool).ApplyTopic,
	)

	send := func(update telego.Update) {
		t.Helper()

		require.NoError(t, bh.BaseGroup().HandleUpdate(ctx, bot, update))
	}
	callback := func(data string) {
		t.Helper()

		send(telego.Update{CallbackQuery: &telego.CallbackQuery{
			ID:   "callback",
			From: telego.User{ID: deliveryTelegramID},
			Data: data,
			Message: &telego.Message{
				MessageID: 1,
				Date:      time.Now().Unix(),
				Chat: telego.Chat{
					ID:   deliveryTelegramID,
					Type: telego.ChatTypePrivate,
				},
			},
		}})
	}

	return deliveryBotTest{
		pool:     pool,
		actorID:  actorID,
		send:     send,
		callback: callback,
		screen:   screen,
	}
}

func (b deliveryBotTest) button(t *testing.T, label string) string {
	t.Helper()

	require.NotNil(t, b.screen.ReplyMarkup)

	for _, row := range b.screen.ReplyMarkup.InlineKeyboard {
		for _, button := range row {
			if button.Text == label {
				require.LessOrEqual(t, len(button.CallbackData), 64)

				return button.CallbackData
			}
		}
	}

	t.Fatalf("кнопка %q отсутствует", label)

	return ""
}

func (b deliveryBotTest) auditCount(t *testing.T, action string, count int) {
	t.Helper()

	var actual int

	err := b.pool.QueryRow(t.Context(), `
		select count(*) from audit_events where method = 'bot' and actor_id = $1 and action = $2
	`, b.actorID, action).Scan(&actual)
	require.NoError(t, err)
	require.Equal(t, count, actual)
}

func TestPostgresDeliveryCronCallback(t *testing.T) {
	t.Parallel()

	b := newDeliveryBotTest(t)
	ctx := t.Context()
	_, err := b.pool.Exec(ctx, `
		insert into crons (public_id, name, cron, description, is_active, event_type)
		values ($1, 'daily', '0 9 * * *', 'orders', true, 0), ($2, 'cleanup', '0 10 * * *', null, false, 1)
	`, uuid.New(), uuid.New())
	require.NoError(t, err)

	b.callback("manage_cron")

	button := b.button(t, "Выключить · daily")
	b.button(t, "Включить · cleanup")
	b.callback(button)
	require.Contains(t, b.screen.Text, "сохранено")
	b.button(t, "Включить · daily")

	b.callback(button)
	require.Contains(t, b.screen.Text, "Обновите меню")
	b.callback("start_cron")
	require.Contains(t, b.screen.Text, "Обновите меню")
	b.callback("stop_cron")
	require.Contains(t, b.screen.Text, "Обновите меню")

	var (
		cron, description string
		revision, desired int64
		eventType         int
		active            bool
	)

	err = b.pool.QueryRow(ctx, `
		select cron, description, is_active, event_type, revision, desired_revision
		from crons, scheduler_state where name = 'daily'
	`).Scan(&cron, &description, &active, &eventType, &revision, &desired)
	require.NoError(t, err)
	require.Equal(t, "0 9 * * *", cron)
	require.Equal(t, "orders", description)
	require.False(t, active)
	require.Zero(t, eventType)
	require.EqualValues(t, 2, revision)
	require.EqualValues(t, 2, desired)

	err = b.pool.QueryRow(ctx, "select is_active, revision from crons where name = 'cleanup'").
		Scan(&active, &revision)
	require.NoError(t, err)
	require.False(t, active)
	require.EqualValues(t, 1, revision)
	b.auditCount(t, "cron.update", 1)
}

func TestPostgresDeliveryChatCallback(t *testing.T) {
	t.Parallel()

	b := newDeliveryBotTest(t)
	ctx := t.Context()

	b.send(telego.Update{Message: &telego.Message{
		From: &telego.User{ID: deliveryTelegramID},
		Chat: telego.Chat{
			ID:    -321,
			Type:  telego.ChatTypeGroup,
			Title: "Warehouse",
		},
		Text: "/add",
	}})
	b.auditCount(t, "chat.create", 0)

	_, err := b.pool.Exec(ctx, `
		insert into chats (public_id, chat_id, title, type, is_active, ch_type) values
		  ($1, -321, 'Warehouse', 'group', false, 'tg'),
		  ($2, -322, 'Warehouse', 'group', false, 'tg')`, uuid.New(), uuid.New())
	require.NoError(t, err)
	b.callback("manage_chats")
	b.callback(b.button(t, "💬 Warehouse"))
	require.Contains(t, b.screen.Text, "Участие бота: не подтверждено")
	require.Contains(t, b.screen.Text, "Рассылка: выключена")
	b.callback(b.button(t, "Удалить чат"))

	stale := b.button(t, "Да")

	_, err = b.pool.Exec(
		ctx,
		"update chats set title = 'Updated', revision = revision + 1",
	)
	require.NoError(t, err)
	b.callback(stale)
	require.Contains(t, b.screen.Text, "Обновите меню")
	b.auditCount(t, "chat.delete", 0)

	b.callback("manage_chats")
	b.callback(b.button(t, "💬 Updated"))
	b.callback(b.button(t, "Удалить чат"))
	b.callback(b.button(t, "Да"))
	require.Equal(t, "Чат удалён.", b.screen.Text)
	b.auditCount(t, "chat.delete", 1)

	var remaining int

	err = b.pool.QueryRow(ctx, "select count(*) from chats").Scan(&remaining)
	require.NoError(t, err)
	require.Equal(t, 1, remaining)
}
