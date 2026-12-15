package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/models"

	"github.com/google/uuid"
)

// fakeReportDB возвращает подготовленный отчёт по публичному идентификатору.
type fakeReportDB struct {
	// report содержит отчёт для генерации.
	report *models.Report
	// err задаёт ошибку, возвращаемую тестовой реализацией.
	err error
}

// GetByPublicID возвращает заданный отчёт и ошибку поиска.
func (f fakeReportDB) GetByPublicID(
	_ context.Context,
	_ string,
) (*models.Report, error) {
	return f.report, f.err
}

// fakeReportGenerator возвращает подготовленный результат генерации.
type fakeReportGenerator struct {
	// data задаёт данные, возвращаемые тестовым генератором.
	data models.Data
	// err задаёт ошибку, возвращаемую тестовой реализацией.
	err error
}

// Generate возвращает заданные данные и ошибку генерации.
func (f fakeReportGenerator) Generate(
	_ context.Context,
	_ uuid.UUID,
	_ models.Report,
) (models.Data, error) {
	return f.data, f.err
}

// TestGenerateReport_NotFoundFromDB проверяет, что GenerateReport
// пробрасывает models.ErrNotFound, если отчет с данным public_id не найден в БД.
func TestGenerateReport_NotFoundFromDB(t *testing.T) {
	r := NewReport(
		fakeReportDB{err: models.ErrNotFound},
		(fakeReportGenerator{}).Generate,
		slog.New(slog.DiscardHandler),
	)

	_, err := r.GenerateReport(context.Background(), uuid.NewString())
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("GenerateReport() error = %v, want models.ErrNotFound", err)
	}
}

// TestGenerateReport_NotFoundFromGenerator проверяет, что GenerateReport
// пробрасывает models.ErrNotFound, если сам генератор вернул эту ошибку
// (отчет найден в БД, но генерация сообщает об отсутствии данных).
func TestGenerateReport_NotFoundFromGenerator(t *testing.T) {
	r := NewReport(
		fakeReportDB{report: &models.Report{Name: "r1"}},
		(fakeReportGenerator{err: models.ErrNotFound}).Generate,
		slog.New(slog.DiscardHandler),
	)

	_, err := r.GenerateReport(context.Background(), uuid.NewString())
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("GenerateReport() error = %v, want models.ErrNotFound", err)
	}
}

// TestGenerateReport_ReturnsGeneratedData проверяет, что при успешном поиске
// отчета и успешной генерации GenerateReport возвращает данные без ошибки.
func TestGenerateReport_ReturnsGeneratedData(t *testing.T) {
	want := models.Data{FileName: "out.csv"}
	r := NewReport(
		fakeReportDB{report: &models.Report{Name: "r1"}},
		(fakeReportGenerator{data: want}).Generate,
		slog.New(slog.DiscardHandler),
	)

	got, err := r.GenerateReport(context.Background(), uuid.NewString())
	if err != nil {
		t.Fatalf("GenerateReport() error = %v", err)
	}

	if got.FileName != want.FileName {
		t.Fatalf("GenerateReport() = %+v, want %+v", got, want)
	}
}
