// Package dataset проверяет зависимости и привязки наборов данных.
package dataset

import (
	"slices"

	"github.com/google/uuid"
)

// HasDependencyCycle сообщает, зависит ли какой-либо набор от себя прямо или косвенно.
// deps содержит прямые зависимости всех наборов с учётом предлагаемого изменения.
func HasDependencyCycle(deps map[uuid.UUID][]uuid.UUID) bool {
	return hasCycle(deps)
}

func hasCycle[T comparable](deps map[T][]T) bool {
	const (
		visiting = iota + 1
		done
	)

	state := make(map[T]uint8, len(deps))

	var visit func(T) bool

	visit = func(id T) bool {
		switch state[id] {
		case visiting:
			return true
		case done:
			return false
		}

		state[id] = visiting
		if slices.ContainsFunc(deps[id], visit) {
			return true
		}

		state[id] = done

		return false
	}

	for id := range deps {
		if visit(id) {
			return true
		}
	}

	return false
}
