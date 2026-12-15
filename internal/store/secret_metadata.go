package store

import (
	"context"
	"fmt"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// SecretMetadata содержит только открытые метаданные секрета.
type SecretMetadata = sqlcgen.GetSecretMetadataRow

// SecretDetails дополняет метаданные узлами, использующими секрет.
type SecretDetails struct {
	SecretMetadata

	Usage  []deps.SecretUsage
	RunIDs []uuid.UUID
}

// Metadata читает метаданные секрета и его места использования без шифртекста.
func (s *SecretStore) Metadata(
	ctx context.Context,
	id uuid.UUID,
) (SecretDetails, error) {
	row, err := s.q.GetSecretMetadata(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return SecretDetails{}, fmt.Errorf(
			"get secret metadata: %w",
			translateNoRows(err),
		)
	}

	usages, err := deps.SecretUsages(ctx, s.q, []string{row.Name})
	if err != nil {
		return SecretDetails{}, err
	}

	runs, err := deps.RunsUsingSecrets(ctx, s.q, []string{row.Name})
	if err != nil {
		return SecretDetails{}, err
	}

	return SecretDetails{
		SecretMetadata: row,
		Usage:          usages[row.Name],
		RunIDs:         runs[row.Name],
	}, nil
}

// ListMetadata ищет секреты по имени и возвращает страницу с местами использования.
func (s *SecretStore) ListMetadata(
	ctx context.Context,
	search string,
	limit int64,
	offset int64,
) ([]SecretDetails, int64, error) {
	rows, err := s.q.ListSecretMetadata(ctx, sqlcgen.ListSecretMetadataParams{
		Q: search, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list secret metadata: %w", err)
	}

	total, err := s.q.CountSecretMetadata(ctx, search)
	if err != nil {
		return nil, 0, fmt.Errorf("count secret metadata: %w", err)
	}

	items := make([]SecretDetails, len(rows))
	if len(items) == 0 {
		return items, total, nil
	}

	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Name
	}

	usages, err := deps.SecretUsages(ctx, s.q, names)
	if err != nil {
		return nil, 0, err
	}

	runs, err := deps.RunsUsingSecrets(ctx, s.q, names)
	if err != nil {
		return nil, 0, err
	}

	for i, row := range rows {
		items[i] = SecretDetails{
			SecretMetadata: SecretMetadata(row),
			Usage:          usages[row.Name],
			RunIDs:         runs[row.Name],
		}
	}

	return items, total, nil
}
