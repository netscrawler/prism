// Package deps находит зависимости между отчётами и общими сущностями.
package deps

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"support_bot/internal/component"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"

	"github.com/google/uuid"
)

type connectionUsageFinder struct {
	q      *sqlcgen.Queries
	source *connection.Source
}

// NewConnectionUsageFinder читает зависимости запросами вызывающего, в том числе в его транзакции.
// В режиме конфигурации транзитивные ссылки Prometheus берутся из source.
func NewConnectionUsageFinder(
	q *sqlcgen.Queries,
	source *connection.Source,
) connection.UsageFinder {
	return connectionUsageFinder{q: q, source: source}
}

func (f connectionUsageFinder) Find(
	ctx context.Context,
	kind connection.Kind,
	name string,
) ([]connection.Usage, error) {
	if name == "" {
		return nil, nil
	}

	matchesGrafana := func(string) (bool, error) { return false, nil }
	if kind == connection.Grafana {
		var err error

		matchesGrafana, err = f.grafanaAliases(ctx, name)
		if err != nil {
			return nil, err
		}
	}

	rows, err := f.q.ListConnectionUsageReports(ctx)
	if err != nil {
		return nil, fmt.Errorf("list report DSL for connection usage: %w", err)
	}

	var usages []connection.Usage

	for _, row := range rows {
		report, err := dsl.Parse(row.Dsl)
		if err != nil {
			return nil, fmt.Errorf(
				"read report DSL for connection usage: %w",
				err,
			)
		}

		usage := connection.Usage{
			ReportID: uuid.UUID(
				row.ID.Bytes,
			),
			ReportName: row.Name,
			Archived:   row.Archived,
		}
		for _, node := range report.Nodes {
			rule, alias := NodeConnection(node)
			if alias == "" {
				continue
			}

			matches := alias == name && slices.Contains(rule.Kinds, kind)
			if !matches && kind == connection.Grafana &&
				slices.Contains(rule.Kinds, connection.Prometheus) {
				matches, err = matchesGrafana(alias)
				if err != nil {
					return nil, err
				}
			}

			if matches {
				usage.NodeIDs = append(usage.NodeIDs, node.ID)
			}
		}

		if len(usage.NodeIDs) > 0 {
			usages = append(usages, usage)
		}
	}

	return usages, nil
}

// NodeConnection возвращает правило подключения компонента и фактический ключ узла.
func NodeConnection(node dsl.Node) (component.ConnectionRule, string) {
	def, _ := component.Lookup(node.Component)

	return def.Connection, def.Connection.Resolve(node.Connection)
}

func (f connectionUsageFinder) grafanaAliases(
	ctx context.Context,
	grafana string,
) (func(string) (bool, error), error) {
	if f.source != nil && f.source.Mode() == connection.ConfigMode {
		return func(alias string) (bool, error) {
			cfg, err := connection.GetConfig[connection.PrometheusConfig](
				ctx,
				f.source,
				connection.Prometheus,
				alias,
			)
			if errors.Is(err, connection.ErrNotFound) {
				return false, nil
			}

			return cfg.Grafana == grafana, err
		}, nil
	}

	aliases, err := f.q.ListPrometheusUsingGrafana(ctx, grafana)
	if err != nil {
		return nil, fmt.Errorf(
			"find Prometheus connections using Grafana: %w",
			err,
		)
	}

	return func(alias string) (bool, error) {
		return slices.Contains(aliases, alias), nil
	}, nil
}
