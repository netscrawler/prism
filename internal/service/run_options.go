package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrOptionsUnavailable означает, что вычисление не дало результата.
	ErrOptionsUnavailable = errors.New("parameter options are unavailable")
	// ErrInvalidOptionsColumn означает, что выходная таблица не содержит подходящей колонки.
	ErrInvalidOptionsColumn = errors.New("invalid parameter options column")
)

// ParameterOptionsResult содержит готовый артефакт или состояние ожидающего запуска.
type ParameterOptionsResult struct {
	Artifact sqlcgen.Artifact
	WaitID   string
	RunID    uuid.UUID
}

// ParameterOptions возвращает варианты из кеша или ожидает результат поставленного view.
func (a *RunAdmission) ParameterOptions(
	ctx context.Context, reportID uuid.UUID, name string,
) (ParameterOptionsResult, error) {
	target := runqueue.ParameterOptionsTarget(name)

	var (
		admission runqueue.ViewAdmission
		observer  uuid.UUID
	)

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		report, account, err := visibleReportForView(ctx, q, reportID)
		if err != nil {
			return err
		}

		definition, err := dsl.Parse(report.Dsl)
		if err != nil {
			return fmt.Errorf("read options report DSL: %w", err)
		}

		if definition.ParameterOptions(name) == nil {
			return models.ErrNotFound
		}

		observer = account.AccountID
		admission, err = a.admitView(
			ctx,
			q,
			report,
			account,
			definition,
			target,
			store.RunSnapshotOptions{
				Channel:      runChannelWeb,
				Base:         time.Now(),
				OptionsParam: name,
			},
		)

		return err
	})
	if err != nil {
		return ParameterOptionsResult{}, err
	}

	resultID := admission.ResultID
	if admission.Refreshing {
		resultID, err = a.waitParameterOptions(ctx, admission.PendingRun)
		if err != nil {
			return ParameterOptionsResult{}, err
		}

		if resultID == uuid.Nil {
			return ParameterOptionsResult{
				WaitID: a.viewWaitID(observer, reportID, admission.PendingRun),
				RunID:  admission.RunID,
			}, nil
		}
	}

	return a.readParameterOptions(ctx, reportID, target, resultID)
}

func (a *RunAdmission) waitParameterOptions(
	ctx context.Context, runID uuid.UUID,
) (uuid.UUID, error) {
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		run, err := a.queue.OptionsRun(wait, runID)
		switch {
		case ctx.Err() != nil:
			return uuid.Nil, ctx.Err()
		case wait.Err() != nil:
			return uuid.Nil, nil
		case errors.Is(err, pgx.ErrNoRows):
			return uuid.Nil, ErrOptionsUnavailable
		case err != nil:
			return uuid.Nil, fmt.Errorf("read options run: %w", err)
		case run.CacheState == "succeeded":
			return uuid.UUID(run.ID.Bytes), nil
		case run.ErrorCode != nil && *run.ErrorCode == "invalid_options_column":
			return uuid.Nil, ErrInvalidOptionsColumn
		case run.RunState != "queued" && run.RunState != "running":
			return uuid.Nil, ErrOptionsUnavailable
		}

		select {
		case <-wait.Done():
			return uuid.Nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (a *RunAdmission) readParameterOptions(
	ctx context.Context, reportID uuid.UUID, target string, resultID uuid.UUID,
) (ParameterOptionsResult, error) {
	var result ParameterOptionsResult

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		_, account, err := visibleReportForView(ctx, q, reportID)
		if err != nil {
			return err
		}

		row, err := q.GetLiveDashboard(ctx, sqlcgen.GetLiveDashboardParams{
			ReportID:   pgtype.UUID{Bytes: reportID, Valid: true},
			ResultID:   pgtype.UUID{Bytes: resultID, Valid: true},
			AccountID:  pgtype.UUID{Bytes: account.AccountID, Valid: true},
			Privileged: auth.IsEditorOrAdmin(account),
			NodeID:     target,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("read cached options: %w", err)
		}

		if row.Artifact.Format != "json" {
			return models.ErrNotFound
		}

		result.Artifact = row.Artifact

		return nil
	})

	return result, err
}
