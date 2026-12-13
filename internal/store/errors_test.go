package store

import (
	"errors"
	"testing"

	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
)

// TestTranslateNoRows_MapsPgxErrNoRows проверяет преобразование ошибки отсутствия строки PostgreSQL.
func TestTranslateNoRows_MapsPgxErrNoRows(t *testing.T) {
	err := translateNoRows(pgx.ErrNoRows)
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf(
			"translateNoRows(pgx.ErrNoRows) = %v, want models.ErrNotFound",
			err,
		)
	}
}

// TestTranslateNoRows_PassesThroughOtherErrors проверяет сохранение остальных ошибок без преобразования.
func TestTranslateNoRows_PassesThroughOtherErrors(t *testing.T) {
	other := errors.New("connection reset")
	err := translateNoRows(other)

	if !errors.Is(err, other) {
		t.Fatalf("translateNoRows(other) = %v, want %v unchanged", err, other)
	}
}
