package pipeline

import (
	"context"
	"time"

	"prism/internal/connection"
	"prism/internal/export/table"
)

// LoadDashboardDependencies фиксирует общие зависимости выбранных узлов и проверок.
func (s *Snapshot) LoadDashboardDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
	targets []string,
) ([]string, error) {
	return s.loadDependencies(
		ctx,
		provider,
		scripts,
		&runTarget{nodes: targets, dashboard: true},
	)
}

// RunDashboardGraph возвращает результаты выбранных ветвей. Ошибка проверки запрещает выдачу всего графа.
func (r *Runner) RunDashboardGraph(
	ctx context.Context,
	snap Snapshot,
	targets []string,
	inputs map[string]*table.Table,
	nodeTimeout time.Duration,
) (*Result, error) {
	return r.run(
		ctx,
		snap,
		&runTarget{
			nodes:       targets,
			dashboard:   true,
			inputs:      inputs,
			nodeTimeout: nodeTimeout,
		},
	)
}
