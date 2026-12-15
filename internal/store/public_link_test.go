package store

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

// Идентификаторы ниже задают стабильные значения для тестов публичных ссылок.
const (
	// testPublicID задаёт UUID тестовой публичной ссылки.
	testPublicID = "11111111-1111-1111-1111-111111111111"
)

func TestReportStoreGetByPublicIDUnavailable(t *testing.T) {
	for _, tt := range []struct {
		name    string
		exists  bool
		wantErr error
	}{
		{"unknown link", false, models.ErrNotFound},
		{"unusable link", true, models.ErrLinkExpired},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := pgxmock.NewPool()
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()

			pool.ExpectQuery("GetReportRowByPublicLink").
				WithArgs(pgxmock.AnyArg()).
				WillReturnError(pgx.ErrNoRows)
			pool.ExpectQuery("PublicLinkExists").WithArgs(pgxmock.AnyArg()).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tt.exists))

			s := &ReportStore{q: sqlcgen.New(pool), log: slog.Default()}

			_, err = s.GetByPublicID(t.Context(), testPublicID)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("GetByPublicID() error = %v, want %v", err, tt.wantErr)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestReportStore_CreatePublicLink_UnknownReport проверяет отказ создавать ссылку для отсутствующего отчёта.
func TestReportStore_CreatePublicLink_UnknownReport(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	pool.ExpectQuery("CreatePublicLink").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "nope").
		WillReturnError(pgx.ErrNoRows)

	s := &ReportStore{q: sqlcgen.New(pool), log: slog.Default()}

	if _, err := s.CreatePublicLink(
		context.Background(),
		"nope",
		time.Hour,
	); !errors.Is(
		err,
		models.ErrNotFound,
	) {
		t.Fatalf("CreatePublicLink() error = %v, want ErrNotFound", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Errorf("expectations: %v", err)
	}
}

// TestReportStore_ExpirePublicLink проверяет результат истечения существующей и отсутствующей ссылки.
func TestReportStore_ExpirePublicLink(t *testing.T) {
	tests := []struct {
		// name задаёт имя тестового случая.
		name string
		// exists указывает, существует ли запись в тесте.
		exists bool
		// wantErr задаёт ожидаемую ошибку.
		wantErr error
		// wantExpired указывает, должна ли ссылка считаться истёкшей.
		wantExpired bool
	}{
		{"missing link", false, models.ErrNotFound, false},
		{"already inactive", true, nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := pgxmock.NewPool()
			if err != nil {
				t.Fatalf("pgxmock.NewPool() error = %v", err)
			}
			defer pool.Close()

			pool.ExpectExec("update public_reports set expires_at = now()").
				WithArgs(pgxmock.AnyArg()).
				WillReturnResult(pgxmock.NewResult("UPDATE", 0))

			pool.ExpectQuery("PublicLinkExists").WithArgs(pgxmock.AnyArg()).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tt.exists))

			s := &ReportStore{q: sqlcgen.New(pool), log: slog.Default()}

			expired, err := s.ExpirePublicLink(
				context.Background(),
				testPublicID,
			)
			if !errors.Is(err, tt.wantErr) || expired != tt.wantExpired {
				t.Fatalf("ExpirePublicLink() = %v, %v; want %v, %v",
					expired, err, tt.wantExpired, tt.wantErr)
			}
		})
	}
}
