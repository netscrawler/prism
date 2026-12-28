package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/params"

	"github.com/google/uuid"
)

// Source описывает привязку узла src.dataset к набору.
type Source struct {
	Consumer

	ID      uuid.UUID `json:"dataset_id"`
	nodeID  string
	columns map[string]string
}

// Sources читает прямые ссылки из проверенного графа набора.
func Sources(d dsl.Dataset) ([]Source, error) {
	var sources []Source

	for _, node := range d.Nodes {
		if node.Component != dsl.DatasetSource {
			continue
		}

		var src Source

		if err := json.Unmarshal(node.Properties, &src); err != nil {
			return nil, fmt.Errorf("источник набора %q: %w", node.ID, err)
		}

		src.nodeID = node.ID

		sources = append(sources, src)
	}

	// Пустой ID не может совпасть с узлом графа. Справочник нужен только при обновлении.
	if m := d.Materialization; m != nil && m.Dataset != nil {
		src := m.Dataset

		sources = append(
			sources,
			Source{
				ID:      src.ID,
				Table:   src.Table,
				Version: src.Version,
				columns: src.Columns,
			},
		)
	}

	return sources, nil
}

type version struct {
	id     uuid.UUID
	number int
}

// ErrIncompatible отличает нарушение контракта от ошибки чтения источника.
var ErrIncompatible = errors.New("несовместимая публикация")

// ValidatePublication сравнивает определение с прежним и обходит выбранные версии.
// Для первой публикации previous равен nil. resolve читает источники в той же транзакции.
func ValidatePublication(
	id uuid.UUID,
	candidate dsl.Dataset,
	previous *dsl.Dataset,
	resolve func(uuid.UUID, *int) (Publications, error),
) error {
	var outputs []dsl.DatasetOutput

	if previous != nil {
		if err := checkParameters(
			previous.Parameters,
			candidate.Parameters,
		); err != nil {
			return fmt.Errorf("%w: %w", ErrIncompatible, err)
		}

		outputs = previous.Outputs
	}

	if err := checkOutputs(outputs, candidate.Outputs); err != nil {
		return fmt.Errorf("%w: %w", ErrIncompatible, err)
	}

	return ValidateSources(id, candidate, resolve)
}

// ValidateSources проверяет ссылки и циклы. Для отчёта id равен uuid.Nil.
func ValidateSources(
	id uuid.UUID,
	candidate dsl.Dataset,
	resolve func(uuid.UUID, *int) (Publications, error),
) error {
	deps := make(map[version][]version)

	var visit func(version, dsl.Dataset) error

	visit = func(from version, d dsl.Dataset) error {
		if _, ok := deps[from]; ok {
			return nil
		}

		sources, err := Sources(d)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrIncompatible, err)
		}

		deps[from] = make([]version, 0, len(sources))
		for _, source := range sources {
			if source.ID == from.id ||
				source.ID == id && source.Version == nil {
				return fmt.Errorf(
					"%w: циклическая зависимость наборов",
					ErrIncompatible,
				)
			}

			publications, err := resolve(source.ID, source.Version)
			if err != nil {
				return err
			}

			selected, err := publications.Select(source.Consumer, d.Parameters)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrIncompatible, err)
			}

			if source.columns != nil {
				if err := source.checkColumns(
					d.Parameters,
					selected.Output.Columns,
				); err != nil {
					return err
				}
			}

			to := version{source.ID, selected.Version}

			deps[from] = append(deps[from], to)

			if visitErr := visit(
				to,
				publications.Versions[selected.Version],
			); visitErr != nil {
				return visitErr
			}
		}

		return nil
	}

	if err := visit(version{id: id}, candidate); err != nil {
		return err
	}

	if hasCycle(deps) {
		return fmt.Errorf(
			"%w: циклическая зависимость наборов",
			ErrIncompatible,
		)
	}

	return nil
}

func (s Source) checkColumns(
	decls []params.Decl,
	columns []table.Column,
) error {
	for _, decl := range decls {
		col, ok := s.columns[decl.Name]
		if ok &&
			!slices.Contains(
				columns,
				table.Column{Name: col, Type: table.Type(decl.Type)},
			) {
			return fmt.Errorf(
				"%w: проверьте колонку %q для параметра %q",
				ErrIncompatible,
				col,
				decl.Name,
			)
		}
	}

	return nil
}

func checkOutputs(previous, next []dsl.DatasetOutput) error {
	columns := make(map[string]map[string]table.Column, len(next))
	for _, out := range next {
		if len(out.Columns) == 0 {
			return fmt.Errorf("не объявлены колонки таблицы %q", out.Table)
		}

		types := make(map[string]table.Column, len(out.Columns))
		for _, column := range out.Columns {
			key := table.IdentifierKey(column.Name)
			if strings.TrimSpace(column.Name) == "" ||
				strings.TrimSpace(string(column.Type)) == "" ||
				types[key].Name != "" {
				return fmt.Errorf("некорректная колонка таблицы %q", out.Table)
			}

			types[key] = column
		}

		columns[out.Table] = types
	}

	for _, out := range previous {
		for _, column := range out.Columns {
			if columns[out.Table][table.IdentifierKey(column.Name)] != column {
				return fmt.Errorf(
					"несовместимая колонка %q таблицы %q",
					column.Name,
					out.Table,
				)
			}
		}
	}

	return nil
}

func checkParameters(previous, next []params.Decl) error {
	old := make(map[string]params.Decl, len(previous))
	for _, p := range previous {
		old[p.Name] = p
	}

	for _, p := range next {
		before, exists := old[p.Name]
		if p.Required && p.Default == nil &&
			(!before.Required || before.Default != nil) {
			return fmt.Errorf("теперь требуется параметр %q", p.Name)
		}

		if exists && (before.Type != p.Type || !acceptsPrevious(before, p)) {
			return fmt.Errorf("несовместимый параметр %q", p.Name)
		}

		delete(old, p.Name)
	}

	if len(old) > 0 {
		return errors.New("удалён параметр набора")
	}

	return nil
}

func acceptsPrevious(old, next params.Decl) bool {
	if old.Enum == nil {
		// Без конечного списка вариантов расширение произвольного RE2 не доказать.
		if next.Enum != nil ||
			next.Pattern != nil &&
				(old.Pattern == nil || *next.Pattern != *old.Pattern) {
			return false
		}

		return (next.Minimum == nil || old.Minimum != nil && parameterValue(next, old.Minimum) != nil) &&
			(next.Maximum == nil || old.Maximum != nil && parameterValue(next, old.Maximum) != nil)
	}

	// Проверяем каждое значение один раз, не сканируя enum для каждого варианта.
	allowed := make(map[any]bool, len(next.Enum))
	for _, option := range next.Enum {
		if value := parameterValue(next, option); value != nil {
			allowed[value] = true
		}
	}

	for _, option := range old.Enum {
		value := parameterValue(old, option)
		if value == nil {
			continue
		}

		if next.Enum != nil {
			if !allowed[value] {
				return false
			}
		} else if parameterValue(next, option) == nil {
			return false
		}
	}

	return true
}

func parameterValue(p params.Decl, option json.RawMessage) any {
	p.Enum = nil

	values, _ := params.Validate(
		[]params.Decl{p},
		map[string]json.RawMessage{p.Name: option},
	)

	return values[p.Name]
}
