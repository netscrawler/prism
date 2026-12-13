package document

import (
	"fmt"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
)

func checkChartHierarchy(points []ChartPoint, kind layout.ChartKind) error {
	children := make(map[any][]any)
	parents := make(map[any]int)
	treemap := kind == layout.ChartKindTreemap

	for _, point := range points {
		var from, to any

		switch {
		case treemap && point.Parent != nil:
			from, to = point.Parent, point.Label
		case !treemap && point.Value != nil:
			from, to = point.Source, point.Target
		default:
			continue
		}

		from, to = table.ValueKey(from), table.ValueKey(to)
		children[from] = append(children[from], to)

		if _, exists := parents[from]; !exists {
			parents[from] = 0
		}

		parents[to]++
	}

	if treemap && ambiguousTreemap(points, children) {
		return blockFailure(
			"У родительского узла диаграммы несколько определений.",
		)
	}

	roots := make([]any, 0)
	for label, count := range parents {
		if count == 0 {
			roots = append(roots, label)
		}
	}

	distance := make(map[any]int) // Корневой элемент данных — уровень 1.
	longestPath := 0

	for i := 0; i < len(roots); i++ {
		parent := roots[i]
		for _, child := range children[parent] {
			if treemap {
				distance[child] = max(distance[child], distance[parent]+1)
				longestPath = max(longestPath, distance[child])
			}

			parents[child]--
			if parents[child] == 0 {
				roots = append(roots, child)
			}
		}
	}

	if len(roots) != len(parents) {
		return blockFailure("График содержит цикл.")
	}

	if longestPath >= maxTreemapDepth {
		return BlockError{
			Code: ChartTooLarge,
			Message: fmt.Sprintf(
				"Глубина диаграммы Treemap превышает %d уровней.",
				maxTreemapDepth,
			),
		}
	}

	return nil
}

func ambiguousTreemap(points []ChartPoint, children map[any][]any) bool {
	seen := make(map[any]bool)
	for _, point := range points {
		label := table.ValueKey(point.Label)
		if len(children[label]) == 0 {
			continue
		}

		if seen[label] {
			return true
		}

		seen[label] = true
	}

	return false
}
