package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	q    *sqlcgen.Queries
	pool interface {
		Begin(context.Context) (pgx.Tx, error)
	}
}

// NewRunStore создаёт хранилище истории запусков отчётов.
func NewRunStore(pool *pgxpool.Pool) *RunStore {
	return &RunStore{q: sqlcgen.New(pool), pool: pool}
}

// ReserveID выделяет идентификатор запуска до исполнения графа.
func (s *RunStore) ReserveID(ctx context.Context) (int64, error) {
	return s.q.ReserveReportRunID(ctx)
}

// Insert пишет запуск; текст ошибки режется по рунам, пустые строки -> NULL.
func (s *RunStore) Insert(ctx context.Context, r models.Run) error {
	if rs := []rune(r.Error); len(rs) > maxRunErrorRunes {
		r.Error = string(rs[:maxRunErrorRunes])
	}

	params := sqlcgen.InsertReportRunParams{
		ReportName: r.ReportName,
		Kind:       string(r.Kind),
		Status:     string(r.Status),
		Reason:     nilIfEmpty(r.Reason),
		Error:      nilIfEmpty(r.Error),
		ChatID:     r.ChatID,
		StartedAt:  pgtype.Timestamptz{Time: r.StartedAt, Valid: true},
		FinishedAt: pgtype.Timestamptz{Time: r.FinishedAt, Valid: true},
		DataHash:   nilIfEmpty(r.DataHash),
		RunID:      r.ID,
	}
	if len(r.Nodes) == 0 {
		return s.q.InsertReportRun(ctx, params)
	}

	nodes, err := json.Marshal(r.Nodes)
	if err != nil {
		return fmt.Errorf("marshal run node telemetry: %w", err)
	}

	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.InsertReportRun(ctx, params); err != nil {
			return err
		}

		return q.InsertRunNodeTelemetry(
			ctx,
			sqlcgen.InsertRunNodeTelemetryParams{
				RunID: r.ID,
				Nodes: nodes,
			},
		)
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

	runs := make([]models.Run, len(rows))
	if len(rows) == 0 {
		return runs, nil
	}

	ids := make([]int64, len(rows))
	indexes := make(map[int64]int, len(rows))

	for i, r := range rows {
		ids[i] = r.ID
		indexes[r.ID] = i
		runs[i] = models.Run{
			ID:         r.ID,
			ReportName: r.ReportName,
			Kind:       models.RunKind(r.Kind),
			Status:     models.RunStatus(r.Status),
			Reason:     derefStr(r.Reason),
			Error:      derefStr(r.Error),
			ChatID:     r.ChatID,
			StartedAt:  r.StartedAt.Time,
			FinishedAt: r.FinishedAt.Time,
		}
	}

	nodes, err := s.q.ListRunNodeTelemetry(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, row := range nodes {
		node, err := decodeRunNodeTelemetry(row)
		if err != nil {
			return nil, err
		}

		run := &runs[indexes[row.RunID]]

		run.Nodes = append(run.Nodes, node)
	}

	return runs, nil
}

func decodeRunNodeTelemetry(
	row sqlcgen.RunNodeTelemetry,
) (models.RunNodeTelemetry, error) {
	node := models.RunNodeTelemetry{
		NodeID:     row.NodeID,
		Component:  row.Component,
		State:      row.State,
		DurationMS: row.DurationMs,
		Code:       derefStr(row.Code),
		Message:    derefStr(row.Message),
	}
	if row.StartedAt.Valid {
		node.StartedAt = &row.StartedAt.Time
	}

	if err := json.Unmarshal(row.Tables, &node.Tables); err != nil {
		return node, fmt.Errorf("decode node tables: %w", err)
	}

	if err := json.Unmarshal(row.Artifacts, &node.Artifacts); err != nil {
		return node, fmt.Errorf("decode node artifacts: %w", err)
	}

	return node, nil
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
