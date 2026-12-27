package smtp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"prism/internal/delivery/outcome"
	"prism/internal/pkg/retry"

	"github.com/stretchr/testify/require"
)

func TestBuildMessageEncodesQuotedPrintableBody(t *testing.T) {
	sender := &Sender{cfg: Config{Email: "bot@example.test"}}
	content := sender.buildMessage(Mail{
		Subject:    "Уведомление об отчёте",
		MessageID:  "delivery@example.test",
		Recipients: []string{"ops@example.test"},
		Body:       "Заголовок = тест\nВторая строка",
	})
	msg, err := mail.ReadMessage(bytes.NewReader(content))
	require.NoError(t, err)
	require.Equal(t, "<delivery@example.test>", msg.Header.Get("Message-ID"))
	require.Equal(
		t,
		"quoted-printable",
		msg.Header.Get("Content-Transfer-Encoding"),
	)

	decoded, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	require.NoError(t, err)
	require.Equal(t, "Заголовок = тест\r\nВторая строка\r\n", string(decoded))
}

func TestSMTPRetriesBeforeDataAndStopsAfterBodyTimeout(t *testing.T) {
	tests := []struct {
		name       string
		failMail   bool
		rejectBody bool
		calls      int
		want       outcome.Outcome
	}{
		{
			name:     "transient rejection before DATA",
			failMail: true,
			calls:    2,
			want:     outcome.NotSent,
		},
		{
			name:       "rejection after body",
			rejectBody: true,
			calls:      1,
			want:       outcome.NotSent,
		},
		{name: "timeout after body", calls: 1, want: outcome.Unknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sender := New(
				Config{Host: "localhost", Email: "bot@example.test"},
				nil,
				slog.New(slog.DiscardHandler),
			)
			calls := 0
			err := retry.Do(
				t.Context(),
				retry.Delays{0},
				nil,
				"smtp.Test",
				func(ctx context.Context) error {
					calls++

					server, client := net.Pipe()

					defer client.Close()

					received := make(chan bool, 1)
					go func() {
						received <- serveSMTPTest(server, tt.failMail, tt.rejectBody)
					}()

					attempt, cancel := context.WithTimeout(
						ctx,
						500*time.Millisecond,
					)
					defer cancel()

					err := sender.sendConn(
						attempt,
						client,
						[]byte("test\r\n"),
						[]string{"ops@example.test"},
					)

					_ = client.Close()

					require.Equal(
						t,
						!tt.failMail,
						<-received,
						"SMTP server received the DATA terminator",
					)

					return classify(err)
				},
			)
			require.Error(t, err)
			require.Equal(t, tt.calls, calls)
			require.Equal(t, tt.want, outcome.Of(err))
		})
	}
}

func serveSMTPTest(conn net.Conn, failMail, rejectBody bool) bool {
	defer conn.Close()

	reader := bufio.NewReader(conn)
	for _, reply := range []string{"220 test SMTP", "250-test\r\n250 AUTH PLAIN", "235 authenticated"} {
		if _, err := fmt.Fprintf(conn, "%s\r\n", reply); err != nil {
			return false
		}

		if _, err := reader.ReadString('\n'); err != nil {
			return false
		}
	}

	if failMail {
		_, _ = fmt.Fprint(conn, "421 retry later\r\n")

		return false
	}

	for _, reply := range []string{"250 sender ok", "250 recipient ok", "354 send data"} {
		if _, err := fmt.Fprintf(conn, "%s\r\n", reply); err != nil {
			return false
		}

		if _, err := reader.ReadString('\n'); err != nil {
			return false
		}
	}

	// Прочитываем подтверждение конца DATA и возвращаем отказ или теряем ответ.
	line, err := reader.ReadString('\n')
	if err != nil || line != ".\r\n" {
		return false
	}

	if rejectBody {
		_, _ = fmt.Fprint(conn, "550 message rejected\r\n")
	}

	_, _ = io.Copy(io.Discard, reader)

	return true
}

func TestCheckStopsAfterAuth(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()

	s := New(
		Config{Host: "localhost", Email: "bot@example.test"},
		nil,
		slog.New(slog.DiscardHandler),
	)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)

	defer cancel()

	done := make(chan error, 1)

	go func() { done <- s.sendConn(ctx, client, nil, nil) }()

	defer server.Close()

	reader := bufio.NewReader(server)
	for i, reply := range []string{"220 test SMTP", "250-test\r\n250 AUTH PLAIN", "235 authenticated"} {
		_, err := fmt.Fprintf(server, "%s\r\n", reply)
		require.NoError(t, err)

		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		require.True(
			t,
			strings.HasPrefix(
				line,
				[]string{"EHLO ", "AUTH PLAIN ", "QUIT"}[i],
			),
			line,
		)
	}

	_, err := fmt.Fprint(server, "221 bye\r\n")
	require.NoError(t, err)
	require.NoError(t, <-done)
}
