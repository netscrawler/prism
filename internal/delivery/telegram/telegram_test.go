package telegram

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"prism/internal/export/layout"
	"prism/internal/models"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/require"
)

type messageAPI struct {
	method string
	body   []byte
}

func (a *messageAPI) Call(
	_ context.Context,
	url string,
	data *telegoapi.RequestData,
) (*telegoapi.Response, error) {
	a.method = path.Base(url)
	a.body = data.BodyRaw

	if data.BodyStream != nil {
		if _, err := io.Copy(io.Discard, data.BodyStream); err != nil {
			return nil, err
		}
	}

	return &telegoapi.Response{
		Ok:     true,
		Result: []byte(`{"message_id":17,"chat":{"id":4},"date":0}`),
	}, nil
}

func TestSendTextUsesSelectedTelegramTopic(t *testing.T) {
	t.Parallel()

	api := &messageAPI{}
	bot, err := telego.NewBot(
		"1:"+strings.Repeat("a", 35),
		telego.WithAPICaller(api),
	)
	require.NoError(t, err)

	adapter := NewChatAdaptor(bot, nil, slog.New(slog.DiscardHandler))

	_, err = adapter.SendText(
		t.Context(),
		models.TgChat{ChatID: -123, ThreadID: 42},
		"Смена",
	)
	require.NoError(t, err)
	require.Equal(t, "sendMessage", api.method)
	require.JSONEq(
		t,
		`{"chat_id":-123,"message_thread_id":42,"text":"Смена","parse_mode":"HTML"}`,
		string(api.body),
	)
}

func TestSendMediaUsesPhotoForSingleImage(t *testing.T) {
	t.Parallel()

	api := &messageAPI{}
	bot, err := telego.NewBot(
		"1:"+strings.Repeat("a", 35),
		telego.WithAPICaller(api),
	)
	require.NoError(t, err)

	adapter := NewChatAdaptor(bot, nil, slog.New(slog.DiscardHandler))
	photo := models.NewArtifactData(
		layout.FormatPNG,
		"page.png",
		[]byte("image"),
	)
	sent, err := adapter.SendMedia(
		t.Context(),
		models.TgChat{ChatID: 4},
		[]models.Data{photo},
	)

	require.NoError(t, err)
	require.Equal(t, "sendPhoto", api.method)
	require.Len(t, sent, 1)
	require.Equal(t, 17, sent[0].MessageID)
	require.Equal(t, "image", photo.Data.String())
}

func TestDeleteMsgRecognizesTelegramMissingMessage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)

			_, _ = io.WriteString(
				w,
				`{"ok":false,"error_code":400,"description":"Bad Request: message to delete not found"}`,
			)
		}),
	)
	defer server.Close()

	bot, err := telego.NewBot("1:"+strings.Repeat("a", 35),
		telego.WithAPIServer(server.URL),
		telego.WithAPICaller(HTTPCaller{Client: server.Client()}),
	)
	require.NoError(t, err)

	adapter := NewChatAdaptor(bot, nil, slog.New(slog.DiscardHandler))
	require.NoError(
		t,
		adapter.DeleteMsg(
			t.Context(),
			models.SentMessage{ChatID: 4, MessageID: 17},
		),
	)
}
