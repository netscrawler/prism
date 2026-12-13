package auth

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы задают тестовые значения и шаблоны запросов для token cleanup.
const (
	// purgeTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	purgeTokSQL = "delete from api_tokens"
)

// purgeBefore — данные для проверки purge before.
func purgeBefore() pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: testNow.Add(-24 * time.Hour), Valid: true}
}

// TestPurgeTokens — проверяет сценарий purge tokens.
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

// TestRunTokenCleanup_CancelledContext — проверяет сценарий run token cleanup cancelled context.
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
