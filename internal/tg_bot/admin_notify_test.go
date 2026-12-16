package tgbot

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"path"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/delivery/telegram"
	"support_bot/internal/metrics"
	"support_bot/internal/runlog"
	"support_bot/internal/tg_bot/service"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestAdminAlertDelivery(t *testing.T) {
	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	var sent []telego.SendMessageParams

	caller := testAPICaller(
		func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			require.Equal(t, "sendMessage", path.Base(url))

			var params telego.SendMessageParams

			require.NoError(t, json.Unmarshal(data.BodyRaw, &params))

			sent = append(sent, params)

			return &ta.Response{
				Ok:     true,
				Result: json.RawMessage(`{"message_id":17}`),
			}, nil
		},
	)
	bot, err := telego.NewBot(
		"1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc",
		telego.WithAPICaller(caller),
	)
	require.NoError(t, err)

	var logs bytes.Buffer

	log := slog.New(
		slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}),
	)
	tg := telegram.NewChatAdaptor(bot, nil, log)
	notify := service.NewNotify(tg, auth.NewSessions(pool), log)
	counter := testutil.ToFloat64(metrics.AdminNotifyUndelivered)
	alert := runlog.NewTgAlerter(
		runlog.AlertsConfig{ChatID: -42, ThreadID: 7},
		tg,
		notify,
	)
	require.NoError(t, alert.Alert(t.Context(), "configured alert"))
	require.Len(t, sent, 1)
	require.EqualValues(t, -42, sent[0].ChatID.ID)
	require.Equal(t, 7, sent[0].MessageThreadID)
	require.Equal(t, "configured alert", sent[0].Text)
	require.Empty(t, logs.String())

	const query = "ListAdminTelegramIDs"

	pool.ExpectQuery(query).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"telegram_id"}).AddRow(int64(11)).AddRow(int64(22)))

	sent = nil
	alert = runlog.NewTgAlerter(runlog.AlertsConfig{}, tg, notify)
	require.NoError(t, alert.Alert(t.Context(), "fallback alert"))
	require.Len(t, sent, 2)
	require.EqualValues(t, 11, sent[0].ChatID.ID)
	require.EqualValues(t, 22, sent[1].ChatID.ID)

	for _, message := range sent {
		require.Zero(t, message.MessageThreadID)
		require.Equal(t, "fallback alert", message.Text)
	}

	require.Empty(t, logs.String())
	require.InDelta(
		t,
		counter,
		testutil.ToFloat64(metrics.AdminNotifyUndelivered),
		0,
	)

	pool.ExpectQuery(query).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"telegram_id"}))

	sent = nil

	const privateText = "report name and source error must stay out of logs"

	require.NoError(t, alert.Alert(t.Context(), privateText))
	require.Empty(t, sent)
	require.Contains(t, logs.String(), "level=WARN")
	require.Contains(t, logs.String(), "reason=no_eligible_admins")
	require.NotContains(t, logs.String(), privateText)
	require.InDelta(
		t,
		counter+1,
		testutil.ToFloat64(metrics.AdminNotifyUndelivered),
		0,
	)
	require.NoError(t, pool.ExpectationsWereMet())
}
