package pipeline

import (
	"context"
	"errors"
	"slices"

	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/export/table"
)

const (
	// DatasetStaleWarning не раскрывает причину сбоя и реквизиты источника.
	DatasetStaleWarning = "Не удалось обновить набор данных. Использован последний успешный результат."
)

// LoadDatasetDependencies фиксирует зависимости выбранного выхода и проверок набора.
// Возвращает ID необходимых узлов src.dataset в порядке графа.
func (s *Snapshot) LoadDatasetDependencies(
	ctx context.Context,
	provider connection.Provider,
	scripts ScriptLoader,
	out dsl.DatasetOutput,
) ([]string, error) {
	return s.loadDependencies(
		ctx,
		provider,
		scripts,
		&runTarget{nodes: []string{out.Node}, dataset: true},
	)
}

// RunDataset исполняет опубликованный граф с таблицами вложенных наборов по ID узла.
func (r *Runner) RunDataset(
	ctx context.Context,
	snap Snapshot,
	out dsl.DatasetOutput,
	inputs map[string]*table.Table,
) (*table.Table, error) {
	result, err := r.run(
		ctx,
		snap,
		&runTarget{nodes: []string{out.Node}, dataset: true, inputs: inputs},
	)
	if err != nil {
		return nil, err
	}

	data := result.Nodes[out.Node].Tables[out.Table]
	if data == nil || !slices.Equal(data.Columns, out.Columns) {
		return nil, errors.New("dataset output does not match publication")
	}

	return data, nil
}

func (target *runTarget) bindDatasetInputs(nodes []graphNode) error {
	for _, node := range nodes {
		if node.node.Component != dsl.DatasetSource ||
			node.result.Status == Pruned {
			continue
		}

		data := target.inputs[node.node.ID]
		if data == nil {
			if target.dashboard {
				node.result.Status = Failed
				node.telemetry.State = string(Failed)

				continue
			}

			return sourceError(
				node.node.ID,
				"Нет данных вложенного набора.",
				nil,
			)
		}

		node.result.Tables = map[string]*table.Table{
			node.node.EffectiveOutput(): data,
		}
		node.result.Status = Succeeded
		node.telemetry.State = string(Succeeded)
	}

	return nil
}
