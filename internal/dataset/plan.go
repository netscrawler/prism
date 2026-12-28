package dataset

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"prism/internal/dsl"
	"prism/internal/params"

	"github.com/google/uuid"
)

// ErrInvalidQuery отличает ошибку выбора выхода и привязок от ошибки чтения.
var ErrInvalidQuery = errors.New("недопустимый запрос набора")

// Plan фиксирует выбранные публикации и параметры одного вычисления.
// Inputs индексируется по ID узла src.dataset.
type Plan struct {
	ID         uuid.UUID
	Selection  Selection
	Definition dsl.Dataset
	Params     params.Snapshot
	Inputs     map[string]*Plan
	Key        string
}

// Resolve строит граф по согласованному снимку публикаций.
// Корневой запрос передаёт значения параметров в src.Constants.
func Resolve(
	src Source,
	resolve func(uuid.UUID, *int) (Publications, error),
) (*Plan, error) {
	active := make(map[version]bool)
	plans := make(map[string]*Plan)

	var visit func(Source, []params.Decl, map[string]json.RawMessage) (*Plan, error)

	visit = func(source Source, parent []params.Decl, values map[string]json.RawMessage) (*Plan, error) {
		published, err := resolve(source.ID, source.Version)
		if err != nil {
			return nil, err
		}

		selected, err := published.Select(source.Consumer, parent)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidQuery, err)
		}

		v := version{source.ID, selected.Version}
		if active[v] {
			return nil, fmt.Errorf(
				"%w: циклическая зависимость наборов",
				ErrInvalidQuery,
			)
		}

		active[v] = true

		defer delete(active, v)

		d := published.Versions[selected.Version]
		raw := make(map[string]json.RawMessage, len(d.Parameters))
		maps.Copy(raw, source.Constants)

		for name, ref := range source.References {
			if value, ok := values[ref]; ok {
				raw[name] = value
			}
		}

		snapshot, issues := params.Resolve(
			d.Parameters,
			raw,
			params.SourceRequest,
		)
		if len(issues) > 0 {
			return nil, fmt.Errorf("%w: %w", ErrInvalidQuery, issues[0])
		}

		local, err := json.Marshal(
			[]any{source.ID, selected.Version, source.Table, snapshot.Values},
		)
		if err != nil {
			return nil, err
		}

		key := string(local)

		if plan := plans[key]; plan != nil {
			return plan, nil
		}

		// Передаём исходный JSON, чтобы дата не стала datetime при повторной сериализации.
		for _, decl := range d.Parameters {
			if snapshot.Sources[decl.Name] == params.SourceDefault {
				raw[decl.Name] = decl.Default
			}
		}

		sources, err := Sources(d)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidQuery, err)
		}

		plan := &Plan{
			ID:         source.ID,
			Selection:  selected,
			Definition: d,
			Params:     snapshot,
			Inputs:     make(map[string]*Plan, len(sources)),
		}
		chain := local

		for _, child := range sources {
			input, err := visit(child, d.Parameters, raw)
			if err != nil {
				return nil, err
			}

			plan.Inputs[child.nodeID] = input
			chain = append(chain, input.Key...)
		}

		sum := sha256.Sum256(chain)

		plan.Key = hex.EncodeToString(sum[:])
		plans[key] = plan

		return plan, nil
	}

	return visit(src, nil, nil)
}
