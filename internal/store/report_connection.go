package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"support_bot/internal/component"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"

	"github.com/jackc/pgx/v5"
)

func nodeConnection(node dsl.Node) (component.ConnectionRule, string) {
	def, _ := component.Lookup(node.Component)

	return def.Connection, def.Connection.Resolve(node.Connection)
}

func checkNodeConnection(
	ctx context.Context,
	node dsl.Node,
	provider connection.Provider,
) error {
	rule, name := nodeConnection(node)
	if name == "" {
		return nil
	}

	if provider == nil {
		return errors.New("connection provider is unavailable")
	}

	for _, kind := range rule.Kinds {
		entry, err := provider.Get(ctx, kind, name)
		if errors.Is(err, connection.ErrNotFound) {
			continue
		}

		if err != nil {
			return err
		}

		if cfg, ok := entry.Config.(connection.PrometheusConfig); ok &&
			cfg.Grafana != "" {
			_, err = provider.Get(ctx, connection.Grafana, cfg.Grafana)
		}

		return err
	}

	reason := configuredConnectionError(ctx, provider, name, rule.Kinds)

	return fmt.Errorf(
		"node %q connection %q: %w",
		node.ID,
		name,
		reason,
	)
}

func configuredConnectionError(
	ctx context.Context,
	provider connection.Provider,
	name string,
	expected []connection.Kind,
) error {
	for _, def := range component.All() {
		for _, kind := range def.Connection.Kinds {
			if slices.Contains(expected, kind) {
				continue
			}

			_, err := provider.Get(ctx, kind, name)
			if err == nil {
				return connection.ErrKindMismatch
			}

			if !errors.Is(err, connection.ErrNotFound) {
				return err
			}
		}
	}

	return connection.ErrNotFound
}

func lockNodeConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	node dsl.Node,
) error {
	rule, name := nodeConnection(node)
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
