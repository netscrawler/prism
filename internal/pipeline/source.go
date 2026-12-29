package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"prism/internal/collector"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"
)

func sourceExecutor(
	fetcher collector.SourceFetcher,
	rule component.ConnectionRule,
) executor {
	return func(ctx context.Context, r *execution, i int, _ map[string]inputTable) (nodeOutput, error) {
		node := r.nodes[i].node
		if r.sampleInputs != nil {
			data, err := readSourceSample(
				r.sampleInputs[node.ID],
				node.EffectiveOutput(),
			)
			if err != nil {
				return nodeOutput{}, sourceError(
					node.ID,
					"Выборка источника недоступна.",
					err,
				)
			}

			return singleOutput(node.EffectiveOutput(), data), nil
		}

		if node.Component == dsl.DatasetSource && r.runner.ReadDataset != nil {
			data, warning, err := r.runner.ReadDataset(
				ctx,
				r.datasetActor,
				node,
				r.decls,
				r.params,
			)
			if err != nil || data == nil {
				return nodeOutput{}, sourceError(
					node.ID,
					"Не удалось получить таблицу набора.",
					err,
				)
			}

			out := singleOutput(node.EffectiveOutput(), data)

			out.warning = warning

			return out, nil
		}

		if fetcher == nil {
			return nodeOutput{}, sourceError(
				node.ID,
				"Коллектор не настроен.",
				nil,
			)
		}

		req, err := sourceRequest(ctx, r, node, rule)
		if err != nil {
			return nodeOutput{}, err
		}

		output, err := fetcher.FetchSource(ctx, req)
		if errors.Is(err, collector.ErrSourceSecretUnavailable) {
			return nodeOutput{}, sourceError(
				node.ID,
				unavailable("Недоступен секрет источника", req.Secret),
				err,
			)
		}

		if err != nil || output == nil {
			return nodeOutput{}, sourceError(
				node.ID,
				"Не удалось получить данные источника.",
				err,
			)
		}

		if r.preview || r.dataOnly {
			// A source can return request credentials, including in its column names.
			redactSource(output, req)
		}

		return singleOutput(node.EffectiveOutput(), output), nil
	}
}

func redactSource(data *table.Table, req collector.SourceRequest) {
	values := append(req.Connection.Credentials(), req.Grafana.Credentials()...)

	if req.BoundSecret != nil {
		value := req.BoundSecret.Value
		if value != "" {
			values = append(values, value)
		}

		if user, password, ok := strings.Cut(value.Value(), ":"); ok {
			values = append(
				values,
				secret.BasicAuthCredential(user, secret.String(password)),
			)
			if password != "" {
				values = append(values, secret.String(password))
			}
		}
	}

	if len(values) == 0 {
		return
	}

	redact := secret.ValueRedactor(values...).Replace
	for i := range data.Columns {
		data.Columns[i].Name = redact(data.Columns[i].Name)
	}

	for _, row := range data.Rows {
		for i, value := range row {
			switch value := value.(type) {
			case string:
				row[i] = redact(value)
			case int64, float64, bool:
				if slices.Contains(values, secret.String(fmt.Sprint(value))) {
					row[i] = nil
				}
			}
		}
	}
}

func sourceRequest(
	ctx context.Context,
	r *execution,
	node dsl.Node,
	rule component.ConnectionRule,
) (collector.SourceRequest, error) {
	var props sourceProperties

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return collector.SourceRequest{}, sourceError(
			node.ID,
			"Некорректные свойства источника.",
			err,
		)
	}

	entry, grafana, err := sourceConnections(ctx, r.connections, node, rule)
	if err != nil {
		return collector.SourceRequest{}, err
	}

	for _, key := range slices.Sorted(maps.Keys(props.Params)) {
		value, err := r.runner.engine.EvalStrWithParams(
			ctx, props.Params[key], r.period.From, r.period.To, r.params,
		)
		if err != nil {
			return collector.SourceRequest{}, sourceError(
				node.ID,
				"Не удалось вычислить параметр источника.",
				err,
			)
		}

		props.Params[key] = value
	}

	req := collector.SourceRequest{
		Query:      props.Query,
		Params:     props.Params,
		Options:    props.Options,
		Secret:     props.Secret,
		CardUUID:   props.CardUUID,
		Connection: entry,
		Grafana:    grafana,
	}
	name := cmp.Or(props.Secret, entry.HTTPSecretName)

	if name != "" && r.secrets != nil {
		bound, ok := r.secrets[name]
		if !ok {
			return collector.SourceRequest{}, collector.ErrSourceSecretUnavailable
		}

		req.BoundSecret = &bound
	}

	return req, nil
}

type sourceProperties struct {
	Query    string            `json:"query"`
	Params   map[string]string `json:"params"`
	Options  json.RawMessage   `json:"options"`
	Secret   string            `json:"secret"`
	CardUUID string            `json:"card_uuid"`
}

func sourceConnections(
	ctx context.Context,
	provider connection.Provider,
	node dsl.Node,
	rule component.ConnectionRule,
) (connection.Entry, connection.Entry, error) {
	name := rule.Resolve(node.Connection)
	if name == "" {
		if rule.Required {
			return connection.Entry{}, connection.Entry{}, sourceError(
				node.ID,
				"Не указано подключение источника.",
				nil,
			)
		}

		return connection.Entry{}, connection.Entry{}, nil
	}

	var (
		entry   connection.Entry
		lastErr error
	)

	for _, kind := range rule.Kinds {
		entry, lastErr = provider.Get(ctx, kind, name)
		if !errors.Is(lastErr, connection.ErrNotFound) {
			break
		}
	}

	if lastErr != nil {
		return connection.Entry{}, connection.Entry{}, sourceError(
			node.ID,
			unavailable("Недоступно подключение источника", name),
			lastErr,
		)
	}

	var grafana connection.Entry

	if cfg, ok := entry.Config.(connection.PrometheusConfig); ok &&
		cfg.Grafana != "" {
		grafana, lastErr = provider.Get(ctx, connection.Grafana, cfg.Grafana)
		if lastErr != nil {
			return connection.Entry{}, connection.Entry{}, sourceError(
				node.ID,
				unavailable("Недоступно подключение Grafana", cfg.Grafana),
				lastErr,
			)
		}
	}

	return entry, grafana, nil
}

func unavailable(subject, name string) string {
	if name == "" {
		return subject + "."
	}

	return fmt.Sprintf("%s %q.", subject, secret.Redact(name))
}

func sourceError(nodeID, message string, err error) *NodeError {
	return &NodeError{
		NodeID:  nodeID,
		Code:    "source_failed",
		Message: message,
		cause:   err,
	}
}
