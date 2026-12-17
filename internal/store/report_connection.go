package store

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/dsl"

	"github.com/jackc/pgx/v5"
)

func lockNodeConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	node dsl.Node,
) error {
	rule, name := deps.NodeConnection(node)
	if name == "" {
		return nil
	}

	kinds := make([]string, len(rule.Kinds))
	for i, kind := range rule.Kinds {
		kinds[i] = string(kind)
	}

	row, err := lockReportConnection(ctx, q, name, kinds)
	if err != nil {
		return err
	}

	if row.Kind == string(connection.Prometheus) && row.Grafana != "" {
		_, err = lockReportConnection(
			ctx,
			q,
			row.Grafana,
			[]string{string(connection.Grafana)},
		)
	}

	return err
}

func lockReportConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
	kinds []string,
) (sqlcgen.LockReportConnectionRow, error) {
	row, err := q.LockReportConnection(
		ctx,
		sqlcgen.LockReportConnectionParams{Name: name, Kinds: kinds},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		exists, lookupErr := q.ConnectionNameExists(ctx, name)
		if lookupErr != nil {
			return row, fmt.Errorf("find connection %q: %w", name, lookupErr)
		}

		if exists {
			return row, fmt.Errorf("%w: %q", connection.ErrKindMismatch, name)
		}

		err = connection.ErrNotFound
	}

	if err != nil {
		return row, fmt.Errorf("lock connection %q: %w", name, err)
	}

	return row, nil
}
