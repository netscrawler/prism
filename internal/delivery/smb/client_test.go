package smb

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"testing"
	"time"

	"prism/internal/delivery/guard"
	"prism/internal/delivery/outcome"
	"prism/internal/models"

	"github.com/stretchr/testify/require"
)

// fakeShare имитирует сетевую папку SMB в тестах.
type fakeShare struct {
	failures int // сколько первых записей вернут ошибку
	// writes считает записи файлов тестовой реализацией.
	writes int
	// written содержит записанные тестовые файлы.
	written []byte
	// umounted указывает, была ли размонтирована тестовая папка.
	umounted bool
}

// WriteFile имитирует сбой первых записей, затем запоминает содержимое файла.
func (f *fakeShare) WriteFile(
	_ context.Context,
	_ string,
	data []byte,
	_ os.FileMode,
) error {
	f.writes++
	if f.writes <= f.failures {
		return errors.New("write failed")
	}

	f.written = data

	return nil
}

// Stat разрешает чтение корня тестового ресурса.
func (f *fakeShare) Stat(name string) (os.FileInfo, error) {
	if name == "." {
		return os.Stat(".")
	}

	return nil, os.ErrNotExist
}

// Umount запоминает факт размонтирования тестовой папки.
func (f *fakeShare) Umount() error {
	f.umounted = true

	return nil
}

// newTestSMB создаёт SMB-клиент с тестовой сетевой папкой.
func newTestSMB(fs share) *SMB {
	return &SMB{
		cfg:    Config{Active: true},
		delays: []time.Duration{time.Millisecond, time.Millisecond},
		fs:     fs,
		log:    slog.New(slog.DiscardHandler),
	}
}

// testData создаёт содержимое тестового файла.
func testData() models.Data {
	return models.Data{FileName: "a.txt", Data: bytes.NewBufferString("hello")}
}

// TestCleanupKeepsMonitorContext проверяет сохранение контекста монитора при очистке соединения.
func TestCleanupKeepsMonitorContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fs := &fakeShare{}
	s := newTestSMB(fs)

	s.cancel = cancel

	s.cleanup()

	if ctx.Err() != nil {
		t.Fatal("cleanup cancelled the monitor context")
	}

	if !fs.umounted || s.fs != nil {
		t.Fatal("cleanup did not close fs")
	}
}

// TestCloseCancelsMonitorContext проверяет отмену контекста монитора при закрытии клиента.
func TestCloseCancelsMonitorContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := newTestSMB(&fakeShare{})

	s.cancel = cancel

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if ctx.Err() == nil {
		t.Fatal("Close did not cancel the monitor context")
	}
}

func TestUploadDoesNotRetryUnknownWrite(t *testing.T) {
	fs := &fakeShare{failures: 1}
	s := newTestSMB(fs)

	err := s.Upload(t.Context(), "dir", testData())
	if !errors.Is(err, outcome.ErrUnknown) || fs.writes != 1 {
		t.Fatalf(
			"writes=%d, err=%v, want one attempt with unknown outcome",
			fs.writes,
			err,
		)
	}
}

func TestUploadRechecksAccessAfterAcquiringShare(t *testing.T) {
	fs := &fakeShare{}
	s := newTestSMB(fs)
	denied := errors.New("delivery access revoked")
	ctx := guard.WithCheck(t.Context(), func(context.Context) error {
		if s.mu.TryLock() {
			s.mu.Unlock()

			return nil
		}

		return denied
	})

	if err := s.Upload(ctx, "dir", testData()); !errors.Is(err, denied) {
		t.Fatalf("upload returned %v, want %v", err, denied)
	}

	if fs.writes != 0 {
		t.Fatalf("writes after revoked access: %d, want 0", fs.writes)
	}
}

// TestUploadCancelledContextStopsRetries проверяет прекращение повторов после отмены контекста.
func TestUploadCancelledContextStopsRetries(t *testing.T) {
	fs := &fakeShare{failures: 100}
	s := newTestSMB(fs)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.Upload(ctx, "dir", testData()); err == nil {
		t.Fatal("expected an error")
	}

	if fs.writes != 0 {
		t.Fatalf("writes after ctx cancel: %d, want 0", fs.writes)
	}
}

// TestUploadNilShare проверяет ошибку загрузки без смонтированной папки.
func TestUploadNilShare(t *testing.T) {
	s := newTestSMB(nil)

	if err := s.Upload(context.Background(), "dir", testData()); err == nil {
		t.Fatal("expected smb not connected error")
	}
}

// TestUploadConcurrentWithCleanup проверяет одновременную загрузку и очистку соединения.
func TestUploadConcurrentWithCleanup(*testing.T) {
	s := newTestSMB(&fakeShare{})

	done := make(chan struct{})

	go func() {
		defer close(done)

		_ = s.Upload(context.Background(), "dir", testData())
	}()

	s.cleanup()
	<-done
}

func TestCheckCancelsStalledSession(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	defer listener.Close()

	ctx, cancel := context.WithCancel(t.Context())

	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- Check(ctx, Config{Address: listener.Addr().String(), Active: true, User: "test", Password: "test", Share: "test"})
	}()

	conn, err := listener.Accept()
	require.NoError(t, err)

	defer conn.Close()

	cancel()

	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("SMB check ignored cancellation")
	}
}

func TestProbeReadsShareWithoutWriting(t *testing.T) {
	fs := &fakeShare{}
	client := newTestSMB(fs)
	require.NoError(t, client.check())
	require.Zero(t, fs.writes)
}
