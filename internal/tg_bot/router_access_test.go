package tgbot

import (
	"context"
	"encoding/json"
	"path"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/tg_bot/handlers"
	"support_bot/internal/tg_bot/middlewares"

	"github.com/google/uuid"
	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	th "github.com/mymmrac/telego/telegohandler"
	"github.com/stretchr/testify/require"
)

type testAPICaller func(context.Context, string, *ta.RequestData) (*ta.Response, error)

func (f testAPICaller) Call(
	ctx context.Context,
	url string,
	data *ta.RequestData,
) (*ta.Response, error) {
	return f(ctx, url, data)
}

func TestRouterAccountAccess(t *testing.T) {
	const telegramID int64 = 123

	id := uuid.New()
	current := auth.Principal{
		AccountID: id,
		Login:     "editor",
		Role:      auth.RoleEditor,
	}

	var (
		lookupErr error
		lookups   int
	)

	lookup := func(_ context.Context, gotID int64) (auth.Principal, error) {
		require.Equal(t, telegramID, gotID)

		lookups++

		return current, lookupErr
	}

	var (
		method, text string
		keyboard     json.RawMessage
		actor        audit.Actor
	)

	caller := testAPICaller(
		func(ctx context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			method = path.Base(url)

			var payload struct {
				Text string          `json:"text"`
				Mark json.RawMessage `json:"reply_markup"`
			}

			require.NoError(t, json.Unmarshal(data.BodyRaw, &payload))

			text, keyboard = payload.Text, payload.Mark
			actor, _ = audit.ActorFrom(ctx)

			result := json.RawMessage(`{}`)
			if method == "answerCallbackQuery" {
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

	admin := handlers.NewAdminHandler(bot, nil, nil)
	user := handlers.NewUserHandler(bot, nil)
	NewRouter(bh, admin, &user, middlewares.NewMw(lookup), nil, nil)

	from := telego.User{ID: telegramID}
	chat := telego.Chat{ID: telegramID, Type: telego.ChatTypePrivate}
	msg := func(command string) telego.Update {
		return telego.Update{
			Message: &telego.Message{Text: command, From: &from, Chat: chat},
		}
	}
	cb := func(data string, fromChat telego.Chat) telego.Update {
		return telego.Update{CallbackQuery: &telego.CallbackQuery{
			ID:      "callback",
			From:    from,
			Message: &telego.Message{Chat: fromChat},
			Data:    data,
		}}
	}
	send := func(update telego.Update) {
		t.Helper()

		before := lookups

		method, text, keyboard = "", "", nil

		require.NoError(
			t,
			bh.BaseGroup().HandleUpdate(t.Context(), bot, update),
		)
		require.Equal(
			t,
			before+1,
			lookups,
			"каждый update должен брать текущие права ровно один раз",
		)
	}

	// Редактор открывает админское меню без полномочия доставки.
	send(msg("/admin"))
	require.Equal(t, "sendMessage", method)
	require.Contains(t, string(keyboard), "admin_reports_show_list")
	require.NotContains(t, string(keyboard), "manage_cron")
	require.Equal(
		t,
		audit.Actor{ID: id, Login: "editor", Method: audit.MethodBot},
		actor,
	)
	send(cb("manage_cron", chat))
	require.Equal(t, "answerCallbackQuery", method)
	require.Equal(t, middlewares.StaleCallback, text)

	// Старые кнопки пробного запуска и журнала теряют доступ сразу после понижения.
	current.Role = auth.RoleViewer

	for _, data := range []string{"report_get;1;report;1", "report_runs;1;report;1"} {
		send(cb(data, chat))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, middlewares.StaleCallback, text)
	}

	current.Role = auth.RoleEditor

	for _, other := range []telego.Chat{
		{ID: -1, Type: telego.ChatTypeGroup},
		{ID: telegramID + 1, Type: telego.ChatTypePrivate},
	} {
		send(cb("report_runs;1;report;1", other))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, middlewares.StaleCallback, text)
	}

	// Старый callback содержит название. Числовое название не считается ID записи.
	current.Permissions = auth.EffectivePermissions(auth.RoleAdmin, nil)
	current.Role = auth.RoleAdmin

	send(msg("/admin"))
	require.NotContains(t, string(keyboard), "manage_users")

	for _, data := range []string{
		"manage_users", "list_user", "add_user", "remove_user",
		"delete_user;old_user", "show_user;old_user",
	} {
		send(cb(data, chat))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, "Пользователями управляют в личном кабинете.", text)
	}

	for _, data := range []string{"confirm_delete_chat;19", "delete_chat;19;27", "show_chat;19;27"} {
		send(cb(data, chat))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, middlewares.StaleCallback, text)
	}

	current.MustChangePassword = true

	send(msg("/admin"))
	require.Equal(t, "sendMessage", method)
	require.Contains(t, text, "Смените пароль")
	require.Empty(t, keyboard)

	lookupErr = auth.ErrInvalidCredentials

	send(msg("/admin"))
	require.Equal(t, "sendMessage", method)
	require.Contains(t, text, "привяжите Telegram")
	require.Empty(t, keyboard)
	send(msg("/start"))
	require.Equal(t, "sendMessage", method)
	require.Contains(t, text, "привяжите Telegram")
}
