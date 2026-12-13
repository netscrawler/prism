package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"support_bot/internal/models"
)

// ReportStore задаёт операции чтения и создания отчётов в хранилище.
type ReportStore interface {
	// Load возвращает все собранные отчёты; если часть отчётов собрать не
	// удалось, результат частичный, а ошибка перечисляет несобранные отчёты.
	Load(ctx context.Context) ([]models.Report, error)
	// Create сохраняет новый отчёт и возвращает его идентификатор.
	Create(ctx context.Context, report models.Report) (int64, error)
}

// ReportManager управляет загрузкой, проверкой и сохранением отчётов.
type ReportManager struct {
	// store сохраняет и загружает данные сервиса.
	store ReportStore
	// val проверяет отчёт перед сохранением.
	val *ReportValidation
	// log записывает события и ошибки управления отчётами.
	log *slog.Logger
}

// NewReportManager создаёт менеджер отчётов с хранилищем и валидатором.
func NewReportManager(
	store ReportStore,
	val *ReportValidation,
	log *slog.Logger,
) *ReportManager {
	return &ReportManager{
		store: store,
		val:   val,
		log:   log.With("module", "report_manager"),
	}
}

// Load загружает отчёты из хранилища.
func (m *ReportManager) Load(ctx context.Context) ([]models.Report, error) {
	m.log.InfoContext(ctx, "Loading all reports")

	return m.store.Load(ctx)
}

// Create проверяет и сохраняет новый отчёт.
func (m *ReportManager) Create(ctx context.Context, repr io.Reader) error {
	var report models.Report

	if err := json.NewDecoder(repr).Decode(&report); err != nil {
		m.log.ErrorContext(
			ctx,
			"Failed to unmarshal JSON",
			slog.Any("error", err),
		)

		return err
	}

	m.log.InfoContext(ctx, "Creating report", slog.String("name", report.Name))

	if err := m.val.Validate(ctx, report); err != nil {
		return fmt.Errorf("validate report: %w", err)
	}

	if _, err := m.store.Create(ctx, report); err != nil {
		if errors.Is(err, models.ErrAlreadyExist) {
			return fmt.Errorf("report %q already exists: %w", report.Name, err)
		}

		return fmt.Errorf("create report: %w", err)
	}

	m.log.InfoContext(
		ctx,
		"Report successfully created",
		slog.String("name", report.Name),
	)

	return nil
}
