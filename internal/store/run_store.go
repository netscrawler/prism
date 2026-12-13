package store

import (
	"context"
	"errors"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Ограничения ниже задают максимальный размер полей истории запусков.
const (
	// maxRunErrorRunes ограничивает сохраняемый текст ошибки 4000 символами Unicode.
	maxRunErrorRunes = 4000
)

// RunStore — журнал запусков отчётов поверх sqlc-запросов report_run.sql.
type RunStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
}

// NewRunStore создаёт хранилище истории запусков отчётов.
func NewRunStore(pool *pgxpool.Pool) *RunStore {
	return &RunStore{q: sqlcgen.New(pool)}
}

// Insert пишет запуск; текст ошибки режется по рунам, пустые строки -> NULL.
func (s *RunStore) Insert(ctx context.Context, r models.Run) error {
	if rs := []rune(r.Error); len(rs) > maxRunErrorRunes {
		r.Error = string(rs[:maxRunErrorRunes])
	}

	return s.q.InsertReportRun(ctx, sqlcgen.InsertReportRunParams{
		ReportName: r.ReportName,
		Kind:       string(r.Kind),
		Status:     string(r.Status),
		Reason:     nilIfEmpty(r.Reason),
		Error:      nilIfEmpty(r.Error),
		ChatID:     r.ChatID,
		StartedAt:  pgtype.Timestamptz{Time: r.StartedAt, Valid: true},
		FinishedAt: pgtype.Timestamptz{Time: r.FinishedAt, Valid: true},
		DataHash:   nilIfEmpty(r.DataHash),
	})
}

// LastStatus — статус последнего cron/manual запуска; ok=false, если запусков нет.
func (s *RunStore) LastStatus(
	ctx context.Context,
	reportName string,
) (models.RunStatus, bool, error) {
	st, err := s.q.LastReportRunStatus(ctx, reportName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	return models.RunStatus(st), true, nil
}

// LastSuccessHash — data_hash последнего успешного cron/manual запуска; ok=false, если запусков
// или хэша нет.
func (s *RunStore) LastSuccessHash(
	ctx context.Context,
	reportName string,
) (string, bool, error) {
	h, err := s.q.LastReportRunSuccessHash(ctx, reportName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	if h == nil || *h == "" {
		return "", false, nil
	}

	return *h, true, nil
}

// List возвращает ограниченный список запусков указанного отчёта.
func (s *RunStore) List(
	ctx context.Context,
	reportName string,
	limit int,
) ([]models.Run, error) {
	rows, err := s.q.ListReportRuns(ctx, sqlcgen.ListReportRunsParams{
		ReportName: reportName,
		Limit:      int32(limit), //nolint:gosec // limit мал
	})
	if err != nil {
		return nil, err
	}

	runs := make([]models.Run, 0, len(rows))
	for _, r := range rows {
		runs = append(runs, models.Run{
			ReportName: r.ReportName,
			Kind:       models.RunKind(r.Kind),
			Status:     models.RunStatus(r.Status),
			Reason:     derefStr(r.Reason),
			Error:      derefStr(r.Error),
			ChatID:     r.ChatID,
			StartedAt:  r.StartedAt.Time,
			FinishedAt: r.FinishedAt.Time,
		})
	}

	return runs, nil
}

// DeleteOlderThan удаляет запуски отчётов до указанного времени и возвращает число удалённых строк.
func (s *RunStore) DeleteOlderThan(
	ctx context.Context,
	before time.Time,
) (int64, error) {
	return s.q.DeleteReportRunsBefore(
		ctx,
		pgtype.Timestamptz{Time: before, Valid: true},
	)
}

// nilIfEmpty представляет пустую строку как nil для nullable столбца БД.
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}
