package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/dsl"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CheckDatasetEditor проверяет ссылки валидированного графа от имени редактора.
// Вызывающий удерживает блокировку набора до записи черновика.
func CheckDatasetEditor(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, actor uuid.UUID,
	graph dsl.Dataset,
) error {
	item, err := q.GetDataset(ctx, sqlcgen.GetDatasetParams{
		ID:    pgtype.UUID{Bytes: id, Valid: true},
		Actor: pgtype.UUID{Bytes: actor, Valid: true},
	})
	if err != nil {
		return translateNoRows(err)
	}

	if item.Level != "edit" && item.Level != "manage" {
		return auth.ErrPermissionDenied
	}

	// Локальные подключения отчёта недоступны даже при переносе его узлов.
	_, result, err := validateGraphReferences(
		connection.WithScope(ctx, connection.Scope{}),
		q,
		dsl.Report{Nodes: graph.Nodes},
		actor,
	)
	if err != nil {
		return err
	}

	if !result.Valid {
		return connection.ErrNotFound
	}

	if graph.StorageConnection == "" {
		return nil
	}

	storage, err := q.LockDatasetStorage(ctx, graph.StorageConnection)
	if err == nil {
		err = checkSourceUse(ctx, q, storage, actor)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return connection.ErrNotFound
	}

	return err
}

// DatasetConnectionIDs блокирует прямые и косвенные подключения до конца транзакции.
func DatasetConnectionIDs(
	ctx context.Context,
	q *sqlcgen.Queries,
	nodes []dsl.Node,
) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(nodes))
	seen := make(map[string]connection.Kind)

	lock := func(name string, kinds []connection.Kind) (string, error) {
		if connection.IsLocal(name) {
			return "", connection.ErrNotFound
		}

		if kind, ok := seen[name]; ok {
			if !slices.Contains(kinds, kind) {
				return "", connection.ErrNotFound
			}

			return "", nil
		}

		row, err := q.LockReportConnection(ctx, name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", connection.ErrNotFound
		}

		if err != nil {
			return "", fmt.Errorf("lock dataset connection: %w", err)
		}

		kind := connection.Kind(row.Kind)
		if !slices.Contains(kinds, kind) {
			return "", connection.ErrNotFound
		}

		seen[name] = kind

		ids = append(ids, row.ID.Bytes)

		if kind == connection.Prometheus {
			return row.Grafana, nil
		}

		return "", nil
	}

	for _, node := range nodes {
		rule, name := deps.NodeConnection(node)
		if name == "" {
			continue
		}

		proxy, err := lock(name, rule.Kinds)
		if err != nil {
			return nil, err
		}

		if proxy != "" {
			_, err = lock(proxy, []connection.Kind{connection.Grafana})
			if err != nil {
				return nil, err
			}
		}
	}

	return ids, nil
}

// CheckDatasetConnections проверяет согласия набора независимо от прав потребителя.
// При публикации вызывается вместе с CheckDatasetEditor в той же транзакции.
func CheckDatasetConnections(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	graph dsl.Dataset,
) error {
	ids, err := DatasetConnectionIDs(ctx, q, graph.Nodes)
	if err != nil {
		return err
	}

	for _, source := range ids {
		approved, checkErr := q.DatasetConnectionApproved(
			ctx,
			sqlcgen.DatasetConnectionApprovedParams{
				DatasetID:    pgtype.UUID{Bytes: id, Valid: true},
				ConnectionID: pgtype.UUID{Bytes: source, Valid: true},
			},
		)
		if checkErr != nil {
			return fmt.Errorf("check dataset connection: %w", checkErr)
		}

		if !approved {
			return connection.ErrNotFound
		}
	}

	if graph.StorageConnection == "" {
		return nil
	}

	storage, err := q.LockDatasetStorage(ctx, graph.StorageConnection)
	if errors.Is(err, pgx.ErrNoRows) {
		return connection.ErrNotFound
	}

	if err != nil {
		return err
	}

	approved, err := q.DatasetWriteApproved(
		ctx,
		sqlcgen.DatasetWriteApprovedParams{
			DatasetID:    pgtype.UUID{Bytes: id, Valid: true},
			ConnectionID: storage,
		},
	)
	if err != nil {
		return err
	}

	if !approved {
		return connection.ErrNotFound
	}

	return nil
}
