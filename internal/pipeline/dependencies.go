package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/models"
)

// ScriptLoader загружает текст библиотечного скрипта по имени.
type ScriptLoader interface {
	GetByName(context.Context, string) (string, error)
}

// SelectExports оставляет в графе выбранные узлы отчёта, сохраняя остальные узлы и проверки.
func (s *Snapshot) SelectExports(ids []string) {
	if ids == nil {
		return
	}

	s.DSL.Nodes = slices.DeleteFunc(
		slices.Clone(s.DSL.Nodes),
		func(node dsl.Node) bool {
			return node.Component == "snk.report" &&
				!slices.Contains(ids, node.ID)
		},
	)
}

// LoadDependencies фиксирует нужные графу подключения и тексты Lua до сбора данных.
func (s *Snapshot) LoadDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
) error {
	_, err := s.loadDependencies(ctx, provider, scripts, nil)

	return err
}

// LoadPreviewDependencies фиксирует зависимости выбранного узла и его предков.
func (s *Snapshot) LoadPreviewDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
	nodeID string,
) error {
	_, err := s.loadDependencies(
		ctx,
		provider,
		scripts,
		&runTarget{nodes: []string{nodeID}},
	)

	return err
}

func (s *Snapshot) loadDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
	target *runTarget,
) ([]string, error) {
	nodes, err := s.planDependencies(target)
	if err != nil {
		return nil, err
	}

	connections := snapshotConnections{
		provider: provider,
		cache:    make(map[connectionKey]connectionLookup),
	}
	texts := make(map[string]string)
	secrets := make(map[string]struct{})

	var datasetNodes []string

	for _, node := range nodes {
		if node.result.Status == Pruned {
			continue
		}

		switch {
		case node.node.Component == dsl.DatasetSource:
			datasetNodes = append(datasetNodes, node.node.ID)

		case node.kind == component.Source:
			def, _ := component.Lookup(node.node.Component)

			entry, _, err := sourceConnections(
				ctx,
				&connections,
				node.node,
				def.Connection,
			)
			if err != nil {
				return nil, err
			}

			if node.node.Component == "src.http" {
				var props sourceProperties

				if err := json.Unmarshal(
					node.node.Properties,
					&props,
				); err != nil {
					return nil, sourceError(
						node.node.ID,
						"Некорректные свойства источника.",
						err,
					)
				}

				name := cmp.Or(props.Secret, entry.HTTPSecretName)
				if name != "" {
					secrets[name] = struct{}{}
				}
			}

		case node.node.Component == componentLua:
			if err := loadScript(ctx, node, scripts, texts); err != nil {
				// Отсутствие скрипта обработает сам узел, сохранив независимые ветви.
				if target != nil && target.dashboard &&
					errors.Is(err, models.ErrNotFound) {
					continue
				}

				return nil, err
			}
		}
	}

	s.Connections = connections.entries
	s.Scripts = texts
	s.SecretNames = slices.Sorted(maps.Keys(secrets))

	return datasetNodes, nil
}

func loadScript(
	ctx context.Context,
	node graphNode,
	loader ScriptLoader,
	texts map[string]string,
) error {
	var props luaProperties

	if err := json.Unmarshal(node.node.Properties, &props); err != nil {
		return luaError(node.node.ID, err)
	}

	if props.ScriptName == "" {
		return nil
	}

	if _, loaded := texts[props.ScriptName]; loaded {
		return nil
	}

	if loader == nil {
		return luaError(
			node.node.ID,
			errors.New("script loader is unavailable"),
		)
	}

	text, err := loader.GetByName(ctx, props.ScriptName)
	if err != nil {
		return luaError(node.node.ID, err)
	}

	texts[props.ScriptName] = text

	return nil
}

type connectionKey struct {
	kind connection.Kind
	name string
}

type connectionLookup struct {
	entry connection.Entry
	err   error
}

type snapshotConnections struct {
	provider connection.Provider
	cache    map[connectionKey]connectionLookup
	entries  []connection.Entry
}

func (c *snapshotConnections) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	key := connectionKey{kind: kind, name: name}
	if cached, ok := c.cache[key]; ok {
		return cached.entry, cached.err
	}

	if c.provider == nil {
		return connection.Entry{}, connection.ErrNotFound
	}

	entry, err := c.provider.Get(ctx, kind, name)

	c.cache[key] = connectionLookup{entry: entry, err: err}
	if err == nil {
		c.entries = append(c.entries, entry)
	}

	return entry, err
}

// ReportDatasets возвращает только источники набора, нужные выбранной ветке.
func (s *Snapshot) ReportDatasets(preview string) ([]dsl.Node, error) {
	if !slices.ContainsFunc(
		s.DSL.Nodes,
		func(n dsl.Node) bool { return n.Component == dsl.DatasetSource },
	) {
		return nil, nil
	}

	var target *runTarget

	if preview != "" {
		target = &runTarget{nodes: []string{preview}}
	}

	nodes, err := s.planDependencies(target)
	if err != nil {
		return nil, err
	}

	var sources []dsl.Node

	for _, n := range nodes {
		if n.node.Component == dsl.DatasetSource && n.result.Status != Pruned {
			sources = append(sources, n.node)
		}
	}

	return sources, nil
}

func (s *Snapshot) planDependencies(target *runTarget) ([]graphNode, error) {
	if target == nil && s.OptionsParam != "" {
		source := s.DSL.ParameterOptions(s.OptionsParam)
		if source == nil {
			return nil, errors.New("parameter has no options source")
		}

		target = &runTarget{nodes: []string{source.Node}}
	}

	nodes, _, err := plan(s.DSL.Nodes, target, s.ViewNode)

	return nodes, err
}
