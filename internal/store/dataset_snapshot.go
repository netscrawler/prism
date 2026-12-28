package store

import (
	"context"

	"prism/internal/collector"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/pipeline"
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

	snap.Secrets = make(
		map[string]collector.SourceSecret,
		len(snap.SecretNames),
	)
	for _, name := range snap.SecretNames {
		row, err := q.LockRunSecret(ctx, name)
		if err != nil {
			return nil, err
		}

		value, err := s.Secrets.decrypt(name, row.Host, row.Value)
		if err != nil {
			return nil, err
		}

		snap.Secrets[name] = collector.SourceSecret{
			Value: value,
			Host:  row.Host,
		}
	}

	return inputs, nil
}
