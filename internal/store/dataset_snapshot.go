package store

import (
	"context"
	"errors"

	"prism/internal/collector"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/pipeline"

	"github.com/jackc/pgx/v5"
)

// LoadDataset загружает зависимости в транзакции проверки согласий набора.
func (s RunSnapshots) LoadDataset(
	ctx context.Context,
	q *sqlcgen.Queries,
	snap *pipeline.Snapshot,
	out dsl.DatasetOutput,
) ([]string, error) {
	inputs, err := snap.LoadDatasetDependencies(
		ctx,
		s.Connections.ForRun(q),
		runScriptLoader{q},
		out,
	)
	if err != nil {
		return nil, err
	}

	return inputs, s.loadGraphSecrets(ctx, q, snap, false)
}

// LoadDashboard фиксирует зависимости выбранных панелей в транзакции проверки доступа.
func (s RunSnapshots) LoadDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	snap *pipeline.Snapshot,
	targets []string,
) ([]string, error) {
	inputs, err := snap.LoadDashboardDependencies(
		ctx,
		s.Connections.ForRun(q),
		runScriptLoader{q},
		targets,
	)
	if err != nil {
		return nil, err
	}

	return inputs, s.loadGraphSecrets(ctx, q, snap, true)
}

func (s RunSnapshots) loadGraphSecrets(
	ctx context.Context,
	q *sqlcgen.Queries,
	snap *pipeline.Snapshot,
	dashboard bool,
) error {
	snap.Secrets = make(
		map[string]collector.SourceSecret,
		len(snap.SecretNames),
	)
	for _, name := range snap.SecretNames {
		row, err := q.LockRunSecret(ctx, name)
		// При заданной карте секретов узел откажет до вызова коллектора.
		if dashboard && errors.Is(err, pgx.ErrNoRows) {
			continue
		}

		if err != nil {
			return err
		}

		value, err := s.Secrets.decrypt(name, row.Host, row.Value)
		if err != nil {
			return err
		}

		snap.Secrets[name] = collector.SourceSecret{
			Value: value,
			Host:  row.Host,
		}
	}

	return nil
}
