package auth

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции очистки токенов в тестах.
const (
	// purgeTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	purgeTokSQL = "delete from api_tokens"
)

// purgeBefore задаёт границу времени для удаления истёкших токенов.
func purgeBefore() pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: testNow.Add(-24 * time.Hour), Valid: true}
}

// TestPurgeTokens проверяет удаление истёкших API-токенов.
func TestPurgeTokens(t *testing.T) {
	s, pool := newSessions(t)

	pool.ExpectExec(purgeTokSQL).
		WithArgs(purgeBefore()).
		WillReturnResult(pgxmock.NewResult("DELETE", 3))

	n, err := s.PurgeTokens(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestRunTokenCleanup_CancelledContext проверяет остановку очистки токенов после отмены контекста.
func TestRunTokenCleanup_CancelledContext(t *testing.T) {
	s, pool := newSessions(t)

	pool.ExpectExec(purgeTokSQL).
		WithArgs(purgeBefore()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectExec("delete from telegram_link_issues").
		WillReturnResult(pgxmock.NewResult("DELETE", 0))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})

	go func() {
		s.RunTokenCleanup(ctx, slog.New(slog.DiscardHandler))
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunTokenCleanup did not exit")
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
