package telegram

import (
	"context"
	"io"
	"log/slog"
	"path"
	"strings"
	"testing"

	"support_bot/internal/export/layout"
	"support_bot/internal/models"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/require"
)

type photoAPI struct{ method string }

func (a *photoAPI) Call(
	_ context.Context,
	url string,
	data *telegoapi.RequestData,
) (*telegoapi.Response, error) {
	a.method = path.Base(url)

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

func TestSendMediaUsesPhotoForSingleImage(t *testing.T) {
	t.Parallel()

	api := &photoAPI{}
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
