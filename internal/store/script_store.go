package store

import (
	"context"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ScriptStore загружает и сохраняет Lua-скрипты в PostgreSQL.
type ScriptStore struct {
	pool txBeginner

	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
}

// NewScriptStore создаёт хранилище скриптов поверх пула PostgreSQL.
func NewScriptStore(pool *pgxpool.Pool) *ScriptStore {
	return &ScriptStore{pool: pool, q: sqlcgen.New(pool)}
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
	params := sqlcgen.SaveScriptIfAbsentParams{Name: name, Script: script}
	if _, ok := audit.ActorFrom(ctx); !ok {
		_, err := s.q.SaveScriptIfAbsent(ctx, params)
		if err != nil {
			return fmt.Errorf("save script: %w", err)
		}

		return nil
	}

	return ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		inserted, err := q.SaveScriptIfAbsent(ctx, params)
		if err != nil {
			return fmt.Errorf("save script: %w", err)
		}

		if inserted == 0 {
			return nil
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "script.save", ObjectType: "script", ObjectKey: name,
			Result: audit.ResultSuccess,
		})
	})
}
