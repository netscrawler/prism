// Package service реализует операции над отчётами и скриптами.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"support_bot/internal/models"
	"support_bot/internal/runqueue"

	"github.com/google/uuid"
)

// ReportDB задаёт поиск отчёта по его публичному идентификатору.
type ReportDB interface {
	// GetByPublicID возвращает отчёт по действующей публичной ссылке.
	GetByPublicID(ctx context.Context, reportID string) (*models.Report, error)
}

// ReportGenerator исполняет отчёт по публичной ссылке.
type ReportGenerator func(context.Context, uuid.UUID, models.Report) (models.Data, error)

// Report объединяет поиск отчёта и генерацию его содержимого.
type Report struct {
	// db загружает отчёты из хранилища.
	db ReportDB
	// gen создаёт содержимое отчёта.
	gen ReportGenerator
	// log записывает события и ошибки генерации отчёта.
	log *slog.Logger
}

// NewReport создаёт сервис генерации отчёта по публичной ссылке.
func NewReport(db ReportDB, gen ReportGenerator, log *slog.Logger) *Report {
	return &Report{
		db:  db,
		gen: gen,
		log: log.With(slog.Any("module", "report_generator")),
	}
}

// GenerateReport проверяет публичную ссылку, загружает отчёт и генерирует его данные.
func (r *Report) GenerateReport(
	ctx context.Context,
	reportID string,
) (models.Data, error) {
	token, err := uuid.Parse(reportID)
	if err != nil {
		return models.Data{}, models.ErrNotFound
	}

	data, err := r.generatePublic(ctx, token, reportID)
	if errors.Is(err, runqueue.ErrPublicReportChanged) {
		data, err = r.generatePublic(ctx, token, reportID)
	}

	if err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return models.Data{}, models.ErrNotFound
		}

		return models.Data{},
			fmt.Errorf("%w: generate report: %w", models.ErrInternal, err)
	}

	return data, nil
}

func (r *Report) generatePublic(
	ctx context.Context,
	token uuid.UUID,
	reportID string,
) (models.Data, error) {
	report, err := r.db.GetByPublicID(ctx, reportID)
	if err != nil {
		return models.Data{}, err
	}

	return r.gen(ctx, token, *report)
}
