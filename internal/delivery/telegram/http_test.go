package telegram

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/delivery/outcome"
	"support_bot/internal/models"
	"support_bot/internal/pkg/retry"

	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/require"
)

func TestTelegramDeliveryRetriesOnlyKnownRejections(t *testing.T) {
	t.Parallel()

	const success = `{"ok":true,"result":{"message_id":17,"chat":{"id":4},"date":0}}`

	tests := []struct {
		name       string
		firstCode  int
		firstBody  string
		want       outcome.Outcome
		wantCalls  int32
		dialFails  bool
		stall      bool
		minElapsed time.Duration
	}{
		{name: "dial", want: outcome.Sent, wantCalls: 1, dialFails: true},
		{
			name:      "api 500",
			firstCode: 500,
			firstBody: `{"ok":false,"error_code":500}`,
			wantCalls: 2,
		},
		{
			name:       "retry_after",
			firstCode:  429,
			firstBody:  `{"ok":false,"error_code":429,"parameters":{"retry_after":1}}`,
			wantCalls:  2,
			minElapsed: time.Second,
		},
		{
			name:      "proxy 502",
			firstCode: 502,
			firstBody: `{"ok":false,"error_code":502}`,
			want:      outcome.Unknown,
			wantCalls: 1,
		},
		{
			name:      "proxy 504",
			firstCode: 504,
			firstBody: `{"ok":false,"error_code":504}`,
			want:      outcome.Unknown,
			wantCalls: 1,
		},
		{
			name:      "missing message id",
			firstCode: 200,
			firstBody: `{"ok":true,"result":null}`,
			want:      outcome.Unknown,
			wantCalls: 1,
		},
		{
			name:      "read timeout",
			stall:     true,
			want:      outcome.Unknown,
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var calls, dials atomic.Int32

			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)

					if calls.Add(1) == 1 {
						if tt.stall {
							<-r.Context().Done()

							return
						}

						if tt.firstCode != 0 {
							w.WriteHeader(tt.firstCode)

							_, _ = io.WriteString(w, tt.firstBody)

							return
						}
					}

					_, _ = io.WriteString(w, success)
				}),
			)
			defer server.Close()

			transport := &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					if dials.Add(1) == 1 && tt.dialFails {
						return nil, &net.OpError{
							Op:  "dial",
							Err: errors.New("test dial failure"),
						}
					}

					return (&net.Dialer{}).DialContext(ctx, network, addr)
				},
			}
			defer transport.CloseIdleConnections()

			bot, err := telego.NewBot(
				"1:"+strings.Repeat("a", 35),
				telego.WithAPIServer(server.URL),
				telego.WithAPICaller(
					HTTPCaller{
						Client: &http.Client{
							Transport: transport,
							Timeout:   500 * time.Millisecond,
						},
					},
				),
			)
			require.NoError(t, err)

			adapter := NewChatAdaptor(
				bot,
				retry.Delays{0},
				slog.New(slog.DiscardHandler),
			)
			start := time.Now()

			_, err = adapter.SendText(
				t.Context(),
				models.TgChat{ChatID: 4},
				"hello",
			)
			require.Equal(
				t,
				tt.want,
				outcome.Of(err),
				"delivery error: %v",
				err,
			)
			require.Equal(t, tt.wantCalls, calls.Load())
			require.GreaterOrEqual(t, time.Since(start), tt.minElapsed)

			if tt.dialFails {
				require.EqualValues(t, 2, dials.Load())
			}
		})
	}
}
