package store

import (
	"context"
	"encoding/json/v2"

	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReplaceDatasetSources заменяет ссылки отчёта или дашборда в транзакции потребителя.
// Вызывающий проверяет права на источники, пустой список снимает все ссылки.
func ReplaceDatasetSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind string,
	id uuid.UUID,
	sources []dataset.Source,
) error {
	consumer := pgtype.UUID{Bytes: id, Valid: true}
	clearSources := sqlcgen.ClearDatasetSourcesParams{
		Kind:       kind,
		ConsumerID: consumer,
	}

	if len(sources) == 0 {
		return q.ClearDatasetSources(ctx, clearSources)
	}

	if err := q.LockDatasetPublications(ctx); err != nil {
		return err
	}

	// Не отправляем в реестр константы и привязки параметров.
	type reference struct {
		ID      uuid.UUID `json:"dataset_id"`
		Version *int      `json:"version"`
	}

	refs := make([]reference, len(sources))
	for i, src := range sources {
		refs[i] = reference{ID: src.ID, Version: src.Version}
	}

	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}

	available, err := q.DatasetSourcesAvailable(ctx, raw)
	if err != nil {
		return err
	}

	if !available {
		return models.ErrNotFound
	}

	if err := q.ClearDatasetSources(ctx, clearSources); err != nil {
		return err
	}

	return q.InsertDatasetSources(ctx, sqlcgen.InsertDatasetSourcesParams{
		Kind: kind, ConsumerID: consumer, Sources: raw,
	})
}
