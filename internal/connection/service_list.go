package connection

import (
	"context"
	"errors"
	"slices"
	"strings"

	"support_bot/internal/db/sqlcgen"

	"golang.org/x/text/cases"
)

// ListFilter ограничивает выдачу по виду и подстроке имени.
type ListFilter struct {
	Kind   Kind
	Query  string
	Limit  int
	Offset int
}

// List возвращает страницу подключений и число записей до пагинации.
func (s *Service) List(
	ctx context.Context,
	filter ListFilter,
) ([]Detail, int, error) {
	fold := cases.Fold()
	query := fold.String(filter.Query)
	matches := func(name string) bool {
		return query == "" || strings.Contains(fold.String(name), query)
	}

	rows, err := s.source.store.q.ListConnections(ctx, string(filter.Kind))
	if err != nil {
		return nil, 0, errors.New("list connections failed")
	}

	rows = slices.DeleteFunc(rows, func(row sqlcgen.Connection) bool {
		return !matches(row.Name)
	})

	page := connectionPage(rows, filter)
	details := make([]Detail, 0, len(page))

	for _, row := range page {
		entry, err := s.source.store.decodeEntry(row)
		if err != nil {
			return nil, 0, errors.New("decode connection failed")
		}

		details = append(details, connectionDetail(entry, nil))
	}

	return details, len(rows), nil
}

func connectionPage(
	items []sqlcgen.Connection,
	filter ListFilter,
) []sqlcgen.Connection {
	start := min(max(filter.Offset, 0), len(items))

	items = items[start:]

	return items[:min(max(filter.Limit, 0), len(items))]
}
