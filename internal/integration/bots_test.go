package integration

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	maxbot "prism/internal/max_bot"
	"prism/internal/pkg/secret"
	"prism/internal/runlog"
	"prism/internal/testpostgres"
	tgbot "prism/internal/tg_bot"

	"github.com/stretchr/testify/require"
)

const (
	tgToken = "1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc"
)

func TestPostgresBotImport(t *testing.T) {
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Method: audit.MethodSession, Login: "admin"},
	)
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	s := New(pool, key)

	var calls atomic.Int32

	proxy := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			if r.URL.Path != "/private-path/bot"+tgToken+"/getMe" ||
				r.Header.Get("Proxy-Authorization") == "" {
				t.Error("unexpected request")
				w.WriteHeader(http.StatusBadRequest)

				return
			}

			_, _ = fmt.Fprint(
				w,
				`{"ok":true,"result":{"id":987,"is_bot":true,"username":"Prism_Bot"}}`,
			)
		}),
	)

	defer proxy.Close()

	legacy := Bots{
		TelegramConfig: tgbot.Config{
			APIProxy:      "http://api.test/private-path",
			TelegramToken: tgToken,
			Proxy: secret.String(
				strings.Replace(proxy.URL, "://", "://login:proxy-secret@", 1),
			),
			BotPoll: 17 * time.Second,
		},
		Alerts: runlog.AlertsConfig{ChatID: -555, ThreadID: 12},
	}

	_, err = New(
		pool,
		nil,
	).Startup(ctx, smtp.Config{}, smb.Config{}, nil, &legacy)
	require.ErrorIs(t, err, ErrKey)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from integration_settings").
			Scan(&count),
	)
	require.Zero(t, count)

	_, err = pool.Exec(
		ctx,
		`insert into integration_settings(channel,revision,active) values ('smtp',6,'{"enabled":false}'),('smb',7,'{"enabled":false}')`,
	)
	require.NoError(t, err)

	active := legacy

	_, err = s.Startup(
		ctx,
		smtp.Config{Host: "ignored"},
		smb.Config{},
		nil,
		&active,
	)
	require.NoError(t, err)
	require.NotNil(t, active.Telegram)
	require.Equal(t, legacy.TelegramConfig, active.TelegramConfig)
	require.Equal(t, legacy.Alerts, active.Alerts)
	require.Equal(t, "Prism_Bot", active.Username)
	require.Nil(t, active.Max)

	mail, err := s.Get(ctx, channelSMTP)
	require.NoError(t, err)
	require.Equal(t, int64(6), mail.Revision)

	state, err := s.Get(ctx, channelTelegram)
	require.NoError(t, err)
	require.Equal(t, "987", state.Active.BotID)
	require.Equal(t, proxy.URL, state.Active.Proxy)
	require.Equal(t, "http://api.test", state.Active.APIProxy)

	var raw string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select active::text from integration_settings where channel='telegram'`).
			Scan(&raw),
	)

	for _, value := range []string{"private-path", tgToken, "proxy-secret"} {
		require.NotContains(t, raw, value)
	}

	in := Input{
		Enabled:  new(true),
		APIProxy: state.Active.APIProxy,
		Proxy:    proxy.URL,
		BotPoll:  "21s",
	}
	checked, err := s.Check(ctx, channelTelegram, state.Revision, in)
	require.NoError(t, err)
	require.Equal(t, "987", checked.Checked.BotID)

	for _, changed := range []string{"http://other.test", "http://api.test/another-path"} {
		in.APIProxy = changed
		_, err = s.Check(ctx, channelTelegram, state.Revision, in)
		require.ErrorIs(t, err, ErrPasswordRequired)
	}

	require.Equal(t, int32(2), calls.Load())

	active = Bots{}
	_, err = s.Startup(ctx, smtp.Config{}, smb.Config{}, nil, &active)
	require.NoError(t, err)
	require.Equal(t, legacy.TelegramConfig, active.TelegramConfig)
	require.Equal(t, int32(3), calls.Load())
}

func TestPostgresBotActivation(t *testing.T) {
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Method: audit.MethodSession, Login: "admin"},
	)
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	s := New(pool, key)

	var id atomic.Int64

	id.Store(101)

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/me":
				_, _ = fmt.Fprint(
					w,
					`{"user_id":310,"is_bot":true,"username":"MaxBot"}`,
				)

			case strings.HasSuffix(r.URL.Path, "/getMe"):
				_, _ = fmt.Fprintf(
					w,
					`{"ok":true,"result":{"id":%d,"is_bot":true}}`,
					id.Load(),
				)

			default:
				t.Error("unexpected bot request")
				w.WriteHeader(http.StatusBadRequest)
			}
		}),
	)

	defer server.Close()

	start := func() Bots {
		t.Helper()

		var b Bots

		_, e := s.Startup(ctx, smtp.Config{}, smb.Config{}, nil, &b)
		require.NoError(t, e)

		return b
	}
	state := func() State {
		t.Helper()

		st, e := s.Get(ctx, channelTelegram)
		require.NoError(t, e)

		return st
	}
	save := func(in Input) {
		t.Helper()

		_, e := s.Save(ctx, channelTelegram, state().Revision, in)
		require.NoError(t, e)
	}

	require.Empty(t, start())

	maxIn := Input{
		Enabled:  new(true),
		Token:    "secret-max-token",
		APIProxy: server.URL,
		BotID:    "310",
	}

	_, err = s.Save(ctx, channelMax, 1, maxIn)
	require.NoError(t, err)

	tg := Input{Enabled: new(true), Token: tgToken, APIProxy: server.URL}
	bad := tg

	bad.Token = "invalid"
	_, err = s.Check(ctx, channelTelegram, 1, bad)
	require.ErrorIs(t, err, ErrCheck)

	checked, err := s.Check(ctx, channelTelegram, 1, tg)
	require.NoError(t, err)
	require.Empty(t, checked.Checked.BotUsername)

	tg.BotID = checked.Checked.BotID

	id.Store(102)

	_, err = s.Save(ctx, channelTelegram, 1, tg)
	require.ErrorIs(t, err, ErrCheck)
	id.Store(101)
	save(tg)
	require.False(t, state().Active.Enabled)
	id.Store(102)

	active := start()
	require.Nil(t, active.Telegram)
	require.NotNil(t, active.Max)
	require.Equal(t, "check_failed", state().ErrorCode)
	require.Equal(t, "101", state().Pending.BotID)
	id.Store(101)

	active = start()
	require.Equal(t, int64(101), active.Telegram.ID())
	require.Empty(t, active.Username)
	require.Equal(
		t,
		maxbot.Config{
			Enabled:  true,
			Token:    secret.String(maxIn.Token),
			APIProxy: secret.String(server.URL),
			BotPoll:  30 * time.Second,
		},
		active.MaxConfig,
	)

	_, err = pool.Exec(
		ctx,
		`insert into accounts(id,login,source,role,telegram_id) values ('00000000-0000-0000-0000-000000000001','user','local','editor',42)`,
	)
	require.NoError(t, err)

	linked := func() bool {
		t.Helper()

		var ok bool

		require.NoError(
			t,
			pool.QueryRow(ctx, "select telegram_id is not null from accounts").
				Scan(&ok),
		)

		return ok
	}
	// Замена старых реквизитов должна работать и после утраты прежнего ключа.
	_, err = pool.Exec(
		ctx,
		`update integration_settings set active=jsonb_set(active,'{ciphertext}','"broken"') where channel='telegram'`,
	)
	require.NoError(t, err)
	require.Nil(t, start().Telegram)
	require.Equal(t, "key_unavailable", state().ErrorCode)
	require.True(t, linked())

	tg.Token = strings.Replace(tgToken, "aaaa", "bbbb", 1)
	save(tg)
	require.Equal(t, tg.Token, start().Telegram.Token())
	require.True(t, linked())

	off := Input{Enabled: new(false)}
	save(off)
	require.Nil(t, start().Telegram)
	require.True(t, linked())
	require.Equal(t, "101", state().Active.BotID)
	id.Store(103)

	tg.BotID = "103"
	save(tg)
	require.True(t, linked())
	require.Equal(t, int64(103), start().Telegram.ID())
	require.False(t, linked())
	require.Equal(t, int64(103), start().Telegram.ID())

	mx, err := s.Get(ctx, channelMax)
	require.NoError(t, err)

	_, err = s.Save(ctx, channelMax, mx.Revision, off)
	require.NoError(t, err)
	require.Nil(t, start().Max)
}

func TestBotInput(t *testing.T) {
	for _, in := range []Input{
		{BotPoll: "0s"},
		{BotPoll: "1.2s"},
		{BotPoll: "61s"},
		{ChatID: "abc"},
		{ThreadID: 2},
		{APIProxy: "https://user:pw@example.test"},
		{APIProxy: "https://api.test?key=abc"},
		{Proxy: "file:///invalid"},
		{Password: "not-a-token"},
	} {
		in.Enabled = new(true)

		_, err := in.botSettings(channelTelegram)
		require.ErrorIs(t, err, ErrInvalid)
	}
}
