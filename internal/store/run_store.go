package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runlog"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RunStore читает журнал запусков и телеметрию графа.
type RunStore struct {
	q         *sqlcgen.Queries
	retention time.Duration
}

// NewRunStore создаёт хранилище истории запусков отчётов.
func NewRunStore(pool *pgxpool.Pool, retention time.Duration) *RunStore {
	if retention <= 0 {
		retention = runlog.DefaultRetention
	}

	return &RunStore{q: sqlcgen.New(pool), retention: retention}
}

func (s *RunStore) journalCutoff() pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: time.Now().Add(-s.retention), Valid: true}
}

// PurgeJournal удаляет завершённые запуски после срока хранения журнала.
func (s *RunStore) PurgeJournal(ctx context.Context) (int64, error) {
	n, err := s.q.DeleteReportRunsBefore(ctx, s.journalCutoff())
	if err != nil {
		return 0, fmt.Errorf("delete expired runs: %w", err)
	}

	return n, nil
}

// PreviousStatus возвращает предыдущий завершённый cron/manual запуск того же отчёта.
func (s *RunStore) PreviousStatus(
	ctx context.Context,
	runID uuid.UUID,
) (models.RunStatus, bool, error) {
	st, err := s.q.LastReportRunStatus(
		ctx,
		pgtype.UUID{Bytes: runID, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	return models.RunStatus(st), true, nil
}

// LastSuccessHash возвращает сохранённый хеш последнего успешного cron/manual запуска.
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
	actor, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, auth.ErrInvalidCredentials
	}

	rows, err := s.q.ListReportRuns(ctx, sqlcgen.ListReportRunsParams{
		AccountID:       pgtype.UUID{Bytes: actor.AccountID, Valid: true},
		ReportName:      reportName,
		RetentionCutoff: s.journalCutoff(),
		Limit:           int32(limit), //nolint:gosec // limit мал
	})
	if err != nil {
		return nil, err
	}

	runs := make([]models.Run, len(rows))
	if len(rows) == 0 {
		return runs, nil
	}

	ids := make([]pgtype.UUID, len(rows))
	indexes := make(map[pgtype.UUID]int, len(rows))

	for i, r := range rows {
		ids[i] = r.ID
		indexes[r.ID] = i

		var snapshot runqueue.BotSnapshot

		if len(r.Snapshot) > 0 {
			decodeErr := json.Unmarshal(r.Snapshot, &snapshot)
			if decodeErr != nil {
				return nil, fmt.Errorf("decode bot run snapshot: %w", decodeErr)
			}
		}

		runs[i] = models.Run{
			ID:         uuid.UUID(r.ID.Bytes),
			ReportName: derefStr(r.ReportName),
			Kind:       models.RunKind(r.Kind),
			Status:     models.RunStatus(r.State),
			Reason:     derefStr(r.SkipReason),
			Error:      derefStr(r.ErrorMessage),
			ErrorCode:  derefStr(r.ErrorCode),
			CreatedAt:  r.CreatedAt.Time,
			ChatID:     snapshot.ChatID,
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
		FailedFormat:  derefStr(row.FailedFormat),
		MissingColumn: derefStr(row.MissingColumn),
		NodeID:        row.NodeID,
		Component:     row.Component,
		State:         row.State,
		DurationMS:    row.DurationMs,
		Code:          derefStr(row.Code),
		Message:       derefStr(row.Message),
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
