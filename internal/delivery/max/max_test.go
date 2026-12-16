package maxadp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/delivery/outcome"
	"support_bot/internal/models"
	"support_bot/internal/pkg/retry"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	maxModel "github.com/max-messenger/max-bot-api-client-go/v2/model"
)

// fakeMax эмулирует API MAX: выдачу upload URL, приём файла и отправку сообщения.
type fakeMax struct {
	// mu защищает состояние тестового API при параллельных вызовах.
	mu         sync.Mutex
	failUpload map[string]bool // имя файла -> всегда 500
	// sendStatus задаёт ошибку отправки тестового API.
	sendStatus int
	// sendCalls считает вызовы отправки тестового API.
	sendCalls int
	// uploadCalls считает вызовы загрузки тестового API.
	uploadCalls map[string]int
	// sent содержит сообщения, отправленные тестовым API.
	sent []maxModel.NewMessageBody
}

func TestDeleteMsgRecognizesMaxMissingMessage(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		body string
		fail bool
	}{
		{name: "missing", body: `{"success":false,"code":"not.found"}`},
		{name: "denied", body: `{"success":false,"code":"chat.denied"}`, fail: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodDelete ||
						r.URL.Query().Get("message_id") != "mid" {
						t.Errorf("unexpected request %s %s", r.Method, r.URL)
					}

					_, _ = io.WriteString(w, tt.body)
				}),
			)
			defer server.Close()

			adapter := New(
				nil,
				server.URL,
				"token",
				nil,
				true,
				slog.New(slog.DiscardHandler),
			)
			err := adapter.DeleteMsg(
				t.Context(),
				models.SentMessage{MessageIDStr: new("mid")},
			)

			if (err != nil) != tt.fail {
				t.Fatalf("DeleteMsg() = %v, want failure %v", err, tt.fail)
			}
		})
	}
}

// apiError отвечает ошибкой API в JSON, иначе клиент MAX сам повторяет запрос с паузами в секунды.
func apiError(w http.ResponseWriter, status int) {
	w.WriteHeader(status)

	_, _ = io.WriteString(w, `{"code":"internal.error","message":"boom"}`)
}

// newAdaptor создаёт адаптер Max с тестовым API.
func newAdaptor(t *testing.T, f *fakeMax) *Adaptor {
	t.Helper()

	f.uploadCalls = map[string]int{}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mux.HandleFunc(
		"POST /uploads",
		func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(maxModel.UploadEndpoint{
				Url: srv.URL + "/up?type=" + r.URL.Query().Get("type"),
			})
		},
	)
	mux.HandleFunc("POST /up", func(w http.ResponseWriter, r *http.Request) {
		_, hdr, err := r.FormFile("data")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		f.mu.Lock()

		f.uploadCalls[hdr.Filename]++

		fail := f.failUpload[hdr.Filename]
		f.mu.Unlock()

		if fail {
			apiError(w, http.StatusInternalServerError)

			return
		}

		tok := "tok-" + hdr.Filename
		if r.URL.Query().Get("type") == string(maxModel.UploadImage) {
			_, _ = io.WriteString(w, `{"photos":{"x":{"token":"`+tok+`"}}}`)

			return
		}

		_, _ = io.WriteString(w, `{"token":"`+tok+`"}`)
	})
	mux.HandleFunc(
		"POST /messages",
		func(w http.ResponseWriter, r *http.Request) {
			var body maxModel.NewMessageBody

			_ = json.NewDecoder(r.Body).Decode(&body)

			f.mu.Lock()

			f.sendCalls++

			f.sent = append(f.sent, body)

			status := f.sendStatus
			f.mu.Unlock()

			if status != 0 {
				apiError(w, status)

				return
			}

			_, _ = io.WriteString(w, `{"message":{"body":{"mid":"m1"}}}`)
		},
	)

	api, err := maxcli.NewApi("token", maxcli.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}

	return New(
		api,
		srv.URL,
		"token",
		retry.Delays{time.Millisecond, time.Millisecond},
		true,
		slog.New(slog.DiscardHandler),
	)
}

// file создаёт тестовый файл для отправки.
func file(name string) models.Data {
	return models.Data{Data: bytes.NewBufferString("data"), FileName: name}
}

// TestSendUploadsPartial проверяет возврат успешных загрузок при ошибке одного вложения.
func TestSendUploadsPartial(t *testing.T) {
	f := &fakeMax{failUpload: map[string]bool{"bad.txt": true}}
	adp := newAdaptor(t, f)

	msg, err := adp.SendDocument(
		context.Background(),
		models.MaxChat{ChatID: 1},
		[]models.Data{file("bad.txt"), file("good.txt")},
	)
	if err == nil || !strings.Contains(err.Error(), "bad.txt") {
		t.Fatalf("want error mentioning bad.txt, got %v", err)
	}

	if msg == nil {
		t.Fatal("want message with the uploaded part")
	}

	if f.sendCalls != 1 || len(f.sent[0].Attachments) != 1 {
		t.Fatalf("sends=%d sent=%+v", f.sendCalls, f.sent)
	}

	if f.uploadCalls["bad.txt"] != 3 {
		t.Fatalf("want 3 upload attempts, got %d", f.uploadCalls["bad.txt"])
	}
}

// TestSendUploadsAllFail проверяет ошибку, когда все вложения не удалось загрузить.
func TestSendUploadsAllFail(t *testing.T) {
	f := &fakeMax{failUpload: map[string]bool{"a.txt": true, "b.txt": true}}
	adp := newAdaptor(t, f)

	msg, err := adp.SendDocument(
		context.Background(),
		models.MaxChat{ChatID: 1},
		[]models.Data{file("a.txt"), file("b.txt")},
	)
	if err == nil {
		t.Fatal("want error")
	}

	if msg != nil || f.sendCalls != 0 {
		t.Fatalf("msg=%v sends=%d", msg, f.sendCalls)
	}
}

// TestSendUploadsAttachType проверяет выбор типа вложения для файлов и изображений.
func TestSendUploadsAttachType(t *testing.T) {
	f := &fakeMax{}
	adp := newAdaptor(t, f)
	chat := models.MaxChat{ChatID: 1}

	if _, err := adp.SendDocument(
		context.Background(),
		chat,
		[]models.Data{file("d.txt")},
	); err != nil {
		t.Fatal(err)
	}

	if _, err := adp.SendMedia(
		context.Background(),
		chat,
		[]models.Data{file("i.png")},
	); err != nil {
		t.Fatal(err)
	}

	if got := f.sent[0].Attachments[0].Type; got != maxModel.AttachFile {
		t.Fatalf("document attached as %q", got)
	}

	if got := f.sent[1].Attachments[0].Type; got != maxModel.AttachImage {
		t.Fatalf("media attached as %q", got)
	}
}

// TestSendTextRetriesAndReturnsLastError проверяет повтор отправки текста и возврат последней ошибки.
func TestSendTextRetriesAndReturnsLastError(t *testing.T) {
	for _, tt := range []struct {
		status int
		calls  int
		want   outcome.Outcome
	}{
		{http.StatusInternalServerError, 3, outcome.NotSent},
		{http.StatusBadGateway, 1, outcome.Unknown},
		{http.StatusGatewayTimeout, 1, outcome.Unknown},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			f := &fakeMax{sendStatus: tt.status}
			adp := newAdaptor(t, f)
			_, err := adp.SendText(t.Context(), models.MaxChat{ChatID: 1}, "hi")

			if outcome.Of(err) != tt.want || f.sendCalls != tt.calls {
				t.Fatalf(
					"calls=%d, err=%v, want %d attempts with outcome %v",
					f.sendCalls,
					err,
					tt.calls,
					tt.want,
				)
			}
		})
	}
}

// TestSendTextCancelledCtxStopsRetries проверяет остановку повторов после отмены контекста.
func TestSendTextCancelledCtxStopsRetries(t *testing.T) {
	f := &fakeMax{sendStatus: http.StatusInternalServerError}
	adp := newAdaptor(t, f)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := adp.SendText(
		ctx,
		models.MaxChat{ChatID: 1},
		"hi",
	); err == nil {
		t.Fatal("want error")
	}

	if f.sendCalls > 1 {
		t.Fatalf("retried after cancel: %d calls", f.sendCalls)
	}
}

func TestSendTextDoesNotRetryAfterResponseTimeout(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		}),
	)
	defer server.Close()

	adp := New(
		nil,
		server.URL,
		"token",
		retry.Delays{0, 0},
		true,
		slog.New(slog.DiscardHandler),
	)

	adp.http.Timeout = 500 * time.Millisecond

	_, err := adp.SendText(t.Context(), models.MaxChat{ChatID: 1}, "hi")
	if !errors.Is(err, outcome.ErrUnknown) || calls.Load() != 1 {
		t.Fatalf(
			"calls=%d, err=%v, want one attempt with unknown outcome",
			calls.Load(),
			err,
		)
	}
}
