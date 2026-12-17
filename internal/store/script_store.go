package store

import (
	"context"
	"fmt"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ScriptStore загружает Lua-скрипты из PostgreSQL для выполнения.
type ScriptStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
}

// NewScriptStore создаёт хранилище скриптов поверх пула PostgreSQL.
func NewScriptStore(pool *pgxpool.Pool) *ScriptStore {
	return &ScriptStore{q: sqlcgen.New(pool)}
}

// GetByName реализует lua.PluginProvider для загрузки исходного кода скрипта.
func (s *ScriptStore) GetByName(
	ctx context.Context,
	name string,
) (string, error) {
	script, err := s.q.GetScriptByName(ctx, name)
	if err != nil {
		return "", fmt.Errorf("get script by name: %w", translateNoRows(err))
	}

	return script, nil
}
