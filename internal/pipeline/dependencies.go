package pipeline

import (
	"context"
	"encoding/json"
	"errors"

	"support_bot/internal/component"
	"support_bot/internal/connection"
)

// ScriptLoader загружает текст библиотечного скрипта по имени.
type ScriptLoader interface {
	GetByName(context.Context, string) (string, error)
}

// LoadDependencies фиксирует нужные графу подключения и тексты Lua до сбора данных.
func (s *Snapshot) LoadDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
) error {
	nodes, _, err := plan(s.DSL.Nodes)
	if err != nil {
		return err
	}

	connections := snapshotConnections{
		provider: provider,
		cache:    make(map[connectionKey]connectionLookup),
	}
	texts := make(map[string]string)

	for _, node := range nodes {
		if node.result.Status == Pruned {
			continue
		}

		switch {
		case node.kind == component.Source:
			def, _ := component.Lookup(node.node.Component)
			if _, _, err := sourceConnections(
				ctx,
				&connections,
				node.node,
				def.Connection,
			); err != nil {
				return err
			}

		case node.node.Component == componentLua:
			if err := loadScript(ctx, node, scripts, texts); err != nil {
				return err
			}
		}
	}

	s.Connections = connections.entries
	s.Scripts = texts

	return nil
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
