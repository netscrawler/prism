// Package deps находит зависимости между отчётами и общими сущностями.
package deps

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"

	"github.com/google/uuid"
)

type connectionUsageFinder struct {
	q *sqlcgen.Queries
}

// NewConnectionUsageFinder читает зависимости запросами вызывающего, в том числе в его транзакции.
func NewConnectionUsageFinder(q *sqlcgen.Queries) connection.UsageFinder {
	return connectionUsageFinder{q: q}
}

func (f connectionUsageFinder) Find(
	ctx context.Context,
	kind connection.Kind,
	name string,
) ([]connection.Usage, error) {
	if name == "" {
		return nil, nil
	}

	var prometheusAliases []string

	if kind == connection.Grafana {
		var err error

		prometheusAliases, err = f.q.ListPrometheusUsingGrafana(ctx, name)
		if err != nil {
			return nil, fmt.Errorf(
				"find Prometheus connections using Grafana: %w",
				err,
			)
		}
	}

	rows, err := f.q.ListConnectionUsageReportsWithAccess(ctx, actor(ctx))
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
			Hidden:     !row.Visible,
		}
		for _, node := range report.Nodes {
			rule, alias := NodeConnection(node)
			if alias == "" {
				continue
			}

			matches := alias == name && slices.Contains(rule.Kinds, kind)
			if !matches && kind == connection.Grafana &&
				slices.Contains(rule.Kinds, connection.Prometheus) {
				matches = slices.Contains(prometheusAliases, alias)
			}

			if !matches {
				continue
			}

			usage.NodeIDs = append(usage.NodeIDs, node.ID)
			if kind != connection.HTTP || len(node.Properties) == 0 {
				continue
			}

			var props struct {
				Secret string `json:"secret"`
			}

			if decodeErr := json.Unmarshal(
				node.Properties,
				&props,
			); decodeErr != nil {
				return nil, decodeErr
			}

			if props.Secret != "" &&
				!slices.Contains(usage.HTTPSecrets, props.Secret) {
				usage.HTTPSecrets = append(usage.HTTPSecrets, props.Secret)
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
