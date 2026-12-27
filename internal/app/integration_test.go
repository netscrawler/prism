package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	apihttp "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/config"
	"prism/internal/integration"
	"prism/internal/models"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"
	tgbot "prism/internal/tg_bot"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"
)

func TestIntegrationBootstrap(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	t.Setenv(bootstrapPasswordEnv, "first admin password")
	require.NoError(t, bootstrapAdmin(ctx, pool, true))

	service := integration.New(pool, nil)
	cfg := config.Default()

	for range 2 {
		lc := fxtest.NewLifecycle(t)
		clients := newDeliveryClients(
			ctx,
			cfg,
			service,
			slog.Default(),
			lc,
			nil,
		)
		require.NoError(t, clients.start(ctx))
		lc.RequireStart().RequireStop()

		for _, channel := range []string{"smtp", "smb", "telegram", "max"} {
			state, err := service.Get(ctx, channel)
			require.NoError(t, err)
			require.False(t, state.Active.Enabled)
			require.Nil(t, state.Pending)
			require.Empty(t, state.ErrorCode)
		}

		cfg.SMTP.Host = "invalid"
		cfg.SMB.Active = true
	}
}

func TestBotWorkersAfterRestart(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Login: "admin", Method: audit.MethodSession},
	)
	key, keyErr := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, keyErr)

	settings := integration.New(pool, key)
	cfg := config.Default()
	sessions := auth.NewSessions(pool)
	log := slog.New(slog.DiscardHandler)

	var (
		tgPoll, maxPoll, alerts, delivered atomic.Int32
		username                           atomic.Value
	)

	username.Store("Prism_dev_bot")

	api := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch path.Base(r.URL.Path) {
			case "getMe":
				_, _ = io.WriteString(
					w,
					`{"ok":true,"result":{"id":123,"is_bot":true,"username":"`+username.Load().(string)+`"}}`,
				)

			case "me":
				_, _ = io.WriteString(w, `{"user_id":456,"is_bot":true}`)
			case "getUpdates":
				var request struct {
					Timeout int `json:"timeout"`
				}

				if json.NewDecoder(r.Body).Decode(&request) != nil ||
					request.Timeout != 7 {
					t.Error("wrong Telegram poll timeout")
				}

				tgPoll.Add(1)
				<-r.Context().Done()

			case "updates":
				if r.URL.Query().Get("timeout") != "9" {
					t.Error("wrong MAX poll timeout")
				}

				maxPoll.Add(1)
				<-r.Context().Done()

			case "sendMessage":
				var message struct {
					ChatID   int64 `json:"chat_id"`
					ThreadID int   `json:"message_thread_id"`
				}

				if json.NewDecoder(r.Body).Decode(&message) != nil ||
					message.ChatID != -42 ||
					message.ThreadID != 9 {
					t.Error("wrong alert destination")
				}

				alerts.Add(1)

				_, _ = io.WriteString(
					w,
					`{"ok":true,"result":{"message_id":1,"chat":{"id":-42}}}`,
				)

			case "messages":
				if r.Header.Get("Authorization") != "max-secret" ||
					r.URL.Query().Get("chat_id") != "123" {
					t.Error("wrong MAX delivery credentials")
				}

				delivered.Add(1)

				_, _ = io.WriteString(
					w,
					`{"message":{"body":{"mid":"message"}}}`,
				)

			default:
				t.Error("unexpected bot API call")
				http.NotFound(w, r)
			}
		}),
	)

	defer api.Close()

	launch := func() (*deliveryClients, botWorkers) {
		lc := fxtest.NewLifecycle(t)
		clients := newDeliveryClients(ctx, cfg, settings, log, lc, sessions)
		lc.RequireStart()
		t.Cleanup(func() { lc.RequireStop() })

		bots := botServices{
			Clients: clients,
			Log:     log,
			Web: apihttp.WebDeps{
				Sessions: sessions,
				Auth:     &handlers.AuthHandler{},
			},
			Forum: &tgbot.TopicBot{},
		}
		jobs, err := bots.prepare(ctx, pool)
		require.NoError(t, err)
		require.Same(t, clients.bots.Telegram, bots.Forum.Bot)

		return clients, jobs
	}
	initial, first := launch()
	require.Nil(t, first.router)

	for channel, input := range map[string]integration.Input{
		"telegram": {Enabled: new(true), Token: "1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc", APIProxy: api.URL, BotPoll: "7s", ChatID: "-42", ThreadID: 9},
		"max":      {Enabled: new(true), Token: "max-secret", APIProxy: api.URL, BotPoll: "9s"},
	} {
		checked, err := settings.Check(ctx, channel, 1, input)
		require.NoError(t, err)

		input.BotID = checked.Checked.BotID
		_, err = settings.Save(ctx, channel, 1, input)
		require.NoError(t, err)
	}

	require.Nil(t, initial.bots.Telegram)
	require.Nil(t, initial.bots.Max)
	require.Zero(t, tgPoll.Load())
	require.Zero(t, maxPoll.Load())

	for i := int32(1); i <= 2; i++ {
		name := "Prism_dev_bot"
		if i == 2 {
			name = "Prism_renamed_bot"
			username.Store(name)
		}

		clients, jobs := launch()
		require.NotNil(t, jobs.router)
		require.Equal(t, name, clients.bots.Username)
		require.NoError(t, clients.Alert(ctx, "alert"))

		_, err := clients.max.SendText(ctx, models.MaxChat{ChatID: 123}, "text")
		require.NoError(t, err)
		require.Equal(t, i, alerts.Load())
		require.Equal(t, i, delivered.Load())

		poll, cancel := context.WithCancel(ctx)

		var wg sync.WaitGroup

		wg.Go(func() { jobs.run(poll) })
		assert.Eventually(
			t,
			func() bool { return tgPoll.Load() >= i && maxPoll.Load() >= i },
			3*time.Second,
			time.Millisecond,
		)
		cancel()
		wg.Wait()
		require.Equal(t, i, tgPoll.Load())
		require.Equal(t, i, maxPoll.Load())
	}

	const nextToken = "9876543210:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc"

	replacement := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/bot" + nextToken + "/getMe":
				_, _ = io.WriteString(
					w,
					`{"ok":true,"result":{"id":9876543210,"is_bot":true}}`,
				)

			case "/me":
				_, _ = io.WriteString(w, `{"user_id":789,"is_bot":true}`)
			case "/bot" + nextToken + "/deleteMessage":
				body, readErr := io.ReadAll(r.Body)
				assert.NoError(t, readErr)
				assert.JSONEq(t, `{"chat_id":-42,"message_id":1}`, string(body))

				_, _ = io.WriteString(w, `{"ok":true,"result":true}`)

			case "/messages":
				assert.Equal(t, http.MethodDelete, r.Method)
				assert.Equal(t, "new-max", r.Header.Get("Authorization"))
				assert.Equal(t, "message", r.URL.Query().Get("message_id"))

				_, _ = io.WriteString(w, `{"success":true}`)

			default:
				t.Error("unexpected replacement request")
				http.NotFound(w, r)
			}
		}),
	)

	defer replacement.Close()

	for channel, token := range map[string]string{"telegram": nextToken, "max": "new-max"} {
		current, readErr := settings.Get(ctx, channel)
		require.NoError(t, readErr)

		input := integration.Input{
			Enabled:  new(true),
			Token:    token,
			APIProxy: replacement.URL,
		}
		checked, checkErr := settings.Check(
			ctx,
			channel,
			current.Revision,
			input,
		)
		require.NoError(t, checkErr)

		input.BotID = checked.Checked.BotID

		_, saveErr := settings.Save(ctx, channel, current.Revision, input)
		require.NoError(t, saveErr)
	}

	active, _ := launch()
	require.NoError(
		t,
		active.tg.DeleteMsg(ctx, models.SentMessage{ChatID: -42, MessageID: 1}),
	)
	require.NoError(
		t,
		active.max.DeleteMsg(
			ctx,
			models.SentMessage{MessageIDStr: new("message")},
		),
	)

	for _, channel := range []string{"telegram", "max"} {
		state, err := settings.Get(ctx, channel)
		require.NoError(t, err)

		_, err = settings.Save(
			ctx,
			channel,
			state.Revision,
			integration.Input{Enabled: new(false)},
		)
		require.NoError(t, err)
	}

	disabled, jobs := launch()
	require.Nil(t, jobs.router)
	require.Nil(t, disabled.bots.Max)
	require.Error(t, disabled.tg.DeleteMsg(ctx, models.SentMessage{}))
	require.Error(t, disabled.max.DeleteMsg(ctx, models.SentMessage{}))
}
