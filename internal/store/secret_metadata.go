package store

import (
	"context"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// SecretMetadata содержит только открытые метаданные секрета.
type SecretMetadata = sqlcgen.LockSecretMetadataRow

// SecretDetails дополняет метаданные узлами, использующими секрет.
type SecretDetails struct {
	SecretMetadata

	Actions auth.ObjectActions

	Usage  []deps.SecretUsage
	RunIDs []uuid.UUID
}

// Metadata читает метаданные секрета и его места использования без шифртекста.
func (s *SecretStore) Metadata(
	ctx context.Context,
	id uuid.UUID,
) (SecretDetails, error) {
	p, _ := auth.PrincipalFrom(ctx)

	row, err := s.q.GetSecretMetadata(
		ctx,
		sqlcgen.GetSecretMetadataParams{
			Actor: pgtype.UUID{Bytes: p.AccountID, Valid: true},
			ID:    pgtype.UUID{Bytes: id, Valid: true},
		},
	)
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

	runs, _, err := deps.RunsUsingSecrets(ctx, s.q, []string{row.Name})
	if err != nil {
		return SecretDetails{}, err
	}

	return SecretDetails{
		SecretMetadata: metadataFields(row),
		Actions:        auth.NewObjectActions(row.Mask, row.CanManage),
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
	mine bool,
) ([]SecretDetails, int64, error) {
	p, _ := auth.PrincipalFrom(ctx)
	actor := pgtype.UUID{Bytes: p.AccountID, Valid: true}

	rows, err := s.q.ListSecretMetadata(ctx, sqlcgen.ListSecretMetadataParams{
		Actor: actor, Mine: mine, Q: search, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list secret metadata: %w", err)
	}

	total, err := s.q.CountSecretMetadata(
		ctx,
		sqlcgen.CountSecretMetadataParams{Actor: actor, Mine: mine, Q: search},
	)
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

	runs, _, err := deps.RunsUsingSecrets(ctx, s.q, names)
	if err != nil {
		return nil, 0, err
	}

	for i, row := range rows {
		items[i] = SecretDetails{
			SecretMetadata: metadataFields(sqlcgen.GetSecretMetadataRow(row)),
			Actions:        auth.NewObjectActions(row.Mask, row.CanManage),
			Usage:          usages[row.Name],
			RunIDs:         runs[row.Name],
		}
	}

	return items, total, nil
}

func metadataFields(row sqlcgen.GetSecretMetadataRow) SecretMetadata {
	return SecretMetadata{
		ID:             row.ID,
		Name:           row.Name,
		Host:           row.Host,
		Revision:       row.Revision,
		UpdatedAt:      row.UpdatedAt,
		UpdatedByID:    row.UpdatedByID,
		UpdatedByLogin: row.UpdatedByLogin,
	}
}
