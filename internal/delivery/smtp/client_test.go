package smtp

import (
	"bytes"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildMessageEncodesQuotedPrintableBody(t *testing.T) {
	sender := &Sender{cfg: Config{Email: "bot@example.test"}}
	content := sender.buildMessage(Mail{
		Subject:    "Уведомление об отчёте",
		Recipients: []string{"ops@example.test"},
		Body:       "Заголовок = тест\nВторая строка",
	})
	msg, err := mail.ReadMessage(bytes.NewReader(content))
	require.NoError(t, err)
	require.Equal(
		t,
		"quoted-printable",
		msg.Header.Get("Content-Transfer-Encoding"),
	)

	decoded, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	require.NoError(t, err)
	require.Equal(t, "Заголовок = тест\r\nВторая строка\r\n", string(decoded))
}
