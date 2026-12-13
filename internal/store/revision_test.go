package store

import (
	"context"
	"errors"
	"testing"

	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

// Запросы ниже задают имена операций для тестов обновления версии.
const (
	// updItems содержит SQL-запрос тестового обновления версии.
	updItems = "UPDATE items"
	// selItems содержит SQL-запрос чтения версии в тесте.
	selItems = "SELECT revision FROM items"
)

// runRevision выполняет тестовое обновление версии записи и возвращает результат.
func runRevision(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
) (pgxmock.PgxPoolIface, int64, error) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}

	t.Cleanup(pool.Close)

	pool.ExpectBegin()
	setup(pool)

	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatalf("Begin() error = %v", err)
	}

	scan := func(query string) func(context.Context) (int64, error) {
		return func(ctx context.Context) (int64, error) {
			var rev int64

			err := tx.QueryRow(ctx, query, 1, int64(7)).Scan(&rev)

			return rev, err
		}
	}

	rev, uerr := UpdateRevision(
		context.Background(),
		scan(updItems),
		scan(selItems),
	)
	if uerr != nil {
		_ = tx.Rollback(context.Background())
	} else {
		_ = tx.Commit(context.Background())
	}

	return pool, rev, uerr
}

// TestUpdateRevision_Success проверяет возврат новой версии после успешного обновления.
func TestUpdateRevision_Success(t *testing.T) {
	pool, rev, err := runRevision(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(updItems).WithArgs(1, int64(7)).
			WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(8)))
		p.ExpectCommit()
	})
	if err != nil || rev != 8 {
		t.Fatalf("UpdateRevision() = %d, %v; want 8, nil", rev, err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestUpdateRevision_Conflict проверяет ошибку конфликта с текущей версией записи.
func TestUpdateRevision_Conflict(t *testing.T) {
	pool, _, err := runRevision(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(updItems).
			WithArgs(1, int64(7)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery(selItems).WithArgs(1, int64(7)).
			WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(7)))
		p.ExpectRollback()
	})

	var vc *VersionConflictError

	if !errors.As(err, &vc) || vc.Current != 7 {
		t.Fatalf("err = %v, want *VersionConflictError{Current: 7}", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestUpdateRevision_NotFound проверяет ошибку отсутствия записи при обновлении версии.
func TestUpdateRevision_NotFound(t *testing.T) {
	pool, _, err := runRevision(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(updItems).
			WithArgs(1, int64(7)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery(selItems).
			WithArgs(1, int64(7)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectRollback()
	})
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("err = %v, want models.ErrNotFound", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestUpdateRevision_OtherErrorSkipsCurrent проверяет, что ошибка обновления не запускает чтение текущей версии.
func TestUpdateRevision_OtherErrorSkipsCurrent(t *testing.T) {
	boom := errors.New("boom")

	pool, _, err := runRevision(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(updItems).WithArgs(1, int64(7)).WillReturnError(boom)
		p.ExpectRollback()
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wrapping %v", err, boom)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
