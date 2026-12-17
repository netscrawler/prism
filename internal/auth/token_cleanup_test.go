package auth

import (
	"context"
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

// TestPurgeSessions сверяет пороги очистки с таймаутами сессий.
func TestPurgeSessions(t *testing.T) {
	s, pool := newSessions(t)

	pool.ExpectExec("DeleteStaleSessions").
		WithArgs(
			pgtype.Timestamptz{Time: testNow.Add(-IdleTimeout), Valid: true},
			pgtype.Timestamptz{
				Time:  testNow.Add(-AbsoluteTimeout),
				Valid: true,
			},
		).
		WillReturnResult(pgxmock.NewResult("DELETE", 2))

	n, err := s.PurgeSessions(t.Context())
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
