package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/dsl"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func lockNodeConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	node dsl.Node,
	actorID uuid.UUID,
) error {
	rule, name := deps.NodeConnection(node)
	if name == "" {
		return nil
	}

	row, err := lockReportConnection(ctx, q, actorID, name, rule.Kinds)
	if err != nil {
		return err
	}

	if row.Kind == string(connection.Prometheus) && row.Grafana != "" {
		_, err = lockReportConnection(
			ctx,
			q,
			actorID,
			row.Grafana,
			[]connection.Kind{connection.Grafana},
		)
	}

	return err
}

func lockReportConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	actorID uuid.UUID,
	name string,
	kinds []connection.Kind,
) (sqlcgen.LockReportConnectionRow, error) {
	row, err := q.LockReportConnection(ctx, name)
	if err == nil {
		err = checkSourceUse(ctx, q, row.ID, actorID)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return row, connection.ErrNotFound
	}

	if err != nil {
		return row, fmt.Errorf("lock report connection: %w", err)
	}

	if !slices.Contains(kinds, connection.Kind(row.Kind)) {
		return row, connection.ErrKindMismatch
	}

	return row, nil
}

func checkSourceUse(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	actorID uuid.UUID,
) error {
	allowed, err := q.CanUseReportSource(ctx, sqlcgen.CanUseReportSourceParams{
		ID: id, Actor: pgtype.UUID{Bytes: actorID, Valid: actorID != uuid.Nil},
	})
	if err != nil {
		return fmt.Errorf("check source permission: %w", err)
	}

	if !allowed {
		return pgx.ErrNoRows
	}

	return nil
}
