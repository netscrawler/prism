package store

import (
	"context"
	"fmt"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ScriptStore загружает и сохраняет Lua-скрипты в PostgreSQL.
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

// Save сохраняет скрипт, не перезаписывая существующий с тем же именем —
// CLI-команда script save исторически не обновляет уже сохранённые скрипты.
func (s *ScriptStore) Save(ctx context.Context, name, script string) error {
	if err := s.q.SaveScriptIfAbsent(
		ctx,
		sqlcgen.SaveScriptIfAbsentParams{Name: name, Script: script},
	); err != nil {
		return fmt.Errorf("save script: %w", err)
	}

	return nil
}
