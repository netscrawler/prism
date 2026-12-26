package tgbot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"path"
	"strings"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"
	"prism/internal/tg_bot/service"
	service_mock "prism/internal/tg_bot/service/mock"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	th "github.com/mymmrac/telego/telegohandler"
	"github.com/stretchr/testify/mock"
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

type testRunLister func(context.Context, string, int) ([]models.Run, error)

func (f testRunLister) List(
	ctx context.Context,
	name string,
	limit int,
) ([]models.Run, error) {
	return f(ctx, name, limit)
}

type botAdmissionStub func(context.Context, string, runqueue.RunRequest, int64) (uuid.UUID, error)

func (f botAdmissionStub) EnqueueBot(
	ctx context.Context,
	key string,
	request runqueue.RunRequest,
	telegramID int64,
) (uuid.UUID, error) {
	return f(ctx, key, request, telegramID)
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
		method, text     string
		keyboard         json.RawMessage
		actor            audit.Actor
		edited, document string
		methods          []string
	)

	caller := testAPICaller(
		func(ctx context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			method = path.Base(url)
			methods = append(methods, method)

			if method == "sendDocument" {
				body, err := io.ReadAll(data.BodyStream)
				require.NoError(t, err)

				document = string(body)

				return &ta.Response{
					Ok:     true,
					Result: json.RawMessage(`{}`),
				}, nil
			}

			var payload struct {
				Text string          `json:"text"`
				Mark json.RawMessage `json:"reply_markup"`
			}

			require.NoError(t, json.Unmarshal(data.BodyRaw, &payload))

			text, keyboard = payload.Text, payload.Mark
			actor, _ = audit.ActorFrom(ctx)

			if method == "editMessageText" {
				edited = payload.Text
			}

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

	started := time.Date(2026, 12, 14, 11, 0, 0, 0, time.Local)
	run := models.Run{
		ID: uuid.UUID{
			42,
		},
		Kind:       models.RunKindWeb,
		Status:     models.RunStatusPartial,
		StartedAt:  started,
		FinishedAt: started.Add(time.Second),
		Nodes: []models.RunNodeTelemetry{{
			NodeID: "<export>", Component: "snk.report", State: "failed",
			StartedAt: &started, DurationMS: 111,
			Tables:    []models.RunNodeTable{{Name: "таблица<&", Rows: 2}},
			Artifacts: []models.RunNodeArtifact{{Name: "файл<&.csv", Size: 3}},
			Code:      "render_failed", Message: "Отклонено <значение>.",
		}},
	}
	runReads := 0
	repo := service_mock.NewMockReportProvider(t)
	reportID := uuid.New()
	reportSuffix := ";" + base64.RawURLEncoding.EncodeToString(
		reportID[:],
	) + ";7;1;"
	repo.EXPECT().
		GetByID(mock.Anything, pgtype.UUID{Bytes: reportID, Valid: true}).
		Return(&models.Report{ID: reportID, Name: "report", Revision: 7, DSL: []byte("{}")}, nil).
		Twice()
	repo.EXPECT().BotReportForPeriod(mock.Anything, reportID, id, true, true).
		Return(sqlcgen.GetBotReportForPeriodRow{
			Revision: 7,
			Dsl: []byte(`{"schema_version":2,"uses_period":true,"parameters":[
				{"name":"region","type":"string","required":true}
			]}`),
		}, nil).Once()

	var keys []string

	admission := botAdmissionStub(func(
		_ context.Context, key string, request runqueue.RunRequest, chatID int64,
	) (uuid.UUID, error) {
		require.Equal(t, telegramID, chatID)
		require.Equal(t, reportID, request.ReportID)
		require.EqualValues(t, 7, request.ReportRevision)
		require.Equal(t, string(models.RunKindTelegram), request.Mode)
		require.NotNil(t, request.Period)
		require.Equal(t, "yesterday", *request.Period.Preset)

		keys = append(keys, key)

		return uuid.New(), nil
	})

	report := service.NewReportService(admission, repo, testRunLister(
		func(_ context.Context, name string, limit int) ([]models.Run, error) {
			require.Equal(t, "report", name)
			require.Equal(t, 10, limit)

			runReads++

			return []models.Run{run}, nil
		},
	), slog.New(slog.DiscardHandler), time.UTC)
	admin := handlers.NewAdminHandler(bot, nil, report)
	user := handlers.NewUserHandler(bot, report)
	NewRouter(bh, admin, user, middlewares.NewMw(lookup), nil, nil, nil)

	from := telego.User{ID: telegramID}
	chat := telego.Chat{ID: telegramID, Type: telego.ChatTypePrivate}
	msg := func(command string) telego.Update {
		return telego.Update{
			Message: &telego.Message{Text: command, From: &from, Chat: chat},
		}
	}
	cb := func(data string, fromChat telego.Chat) telego.Update {
		return telego.Update{CallbackQuery: &telego.CallbackQuery{
			ID:   "callback",
			From: from,
			Message: &telego.Message{
				Chat:      fromChat,
				MessageID: 1,
				Date:      started.Unix(),
			},
			Data: data,
		}}
	}
	send := func(update telego.Update) {
		t.Helper()

		before := lookups

		method, text, keyboard = "", "", nil
		edited, document, methods = "", "", nil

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

	send(msg("/start"))
	require.Contains(t, text, "Prism Bot")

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

	journalCallback := handlers.ReportJournal + reportSuffix + "-"

	send(cb(journalCallback, chat))
	require.Equal(
		t,
		[]string{"editMessageText", "answerCallbackQuery"},
		methods,
		text,
	)
	require.Equal(t, 1, runReads)
	require.Contains(t, edited, "#2a000000-0000-0000-0000-000000000000")
	require.Contains(
		t,
		edited,
		"&lt;export&gt; · snk.report · failed · начало 14.12.2026 11:00:00.000 · 111 мс",
	)
	require.Contains(t, edited, "Строк в таблице таблица&lt;&amp; — 2")
	require.Contains(t, edited, "Артефакт файл&lt;&amp;.csv · 3 Б")
	require.Contains(t, edited, "render_failed Отклонено &lt;значение&gt;.")

	largeDetail := strings.Repeat("ю", 4100) + "<конец>"

	run.Nodes[0].Message = largeDetail

	send(cb(journalCallback, chat))
	require.Equal(
		t,
		[]string{"sendDocument", "editMessageText", "answerCallbackQuery"},
		methods,
	)
	require.Equal(t, 2, runReads)
	require.Contains(t, edited, "#2a000000-0000-0000-0000-000000000000")
	require.Contains(t, edited, "Полный журнал приложен файлом.")
	require.NotContains(t, edited, "snk.report")
	require.Contains(t, document, "run-journal.txt")
	require.Contains(t, document, "<export> · snk.report")
	require.Contains(t, document, largeDetail)

	send(cb(handlers.ReportGet+reportSuffix+"?", chat))
	require.Equal(t, "Отчёт запускается только из личного кабинета.", edited)

	for _, callback := range []string{"report_gen", "report_get", "report_resend"} {
		send(cb(callback+";0;parameterized;1", chat))
		require.Equal(t, middlewares.StaleCallback, text)
	}

	current.Role = auth.RoleViewer

	for _, data := range []string{
		handlers.ReportGet + reportSuffix + "y",
		handlers.ReportManual + reportSuffix + "-",
		journalCallback,
	} {
		send(cb(data, chat))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, middlewares.StaleCallback, text)
		require.Equal(t, []string{"answerCallbackQuery"}, methods)
		require.Equal(t, 2, runReads)
	}

	update := cb(handlers.ReportGenerate+reportSuffix+"y", chat)

	update.UpdateID = 101
	send(update)
	send(update)

	update.UpdateID++
	send(update)
	require.Len(t, keys, 3)
	require.Equal(t, keys[0], keys[1])
	require.NotEqual(t, keys[0], keys[2])
	require.Contains(t, edited, "Отчёт за вчера поставлен в очередь.")

	current.Role = auth.RoleEditor

	for _, other := range []telego.Chat{
		{ID: -1, Type: telego.ChatTypeGroup},
		{ID: telegramID + 1, Type: telego.ChatTypePrivate},
	} {
		send(cb(journalCallback, other))
		require.Equal(t, "answerCallbackQuery", method)
		require.Equal(t, middlewares.StaleCallback, text)
		require.Equal(t, []string{"answerCallbackQuery"}, methods)
		require.Equal(t, 2, runReads)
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
