package connection

import (
	"context"
	"errors"
	"slices"
	"strings"

	"prism/internal/db/sqlcgen"

	"golang.org/x/text/cases"
)

// ListFilter ограничивает выдачу по виду и подстроке имени.
type ListFilter struct {
	Mine   bool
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

	rows, err := s.source.store.q.ListManagedConnections(
		ctx,
		sqlcgen.ListManagedConnectionsParams{
			Kind:  string(filter.Kind),
			Mine:  filter.Mine,
			Actor: connectionActor(ctx),
		},
	)
	if err != nil {
		return nil, 0, errors.New("list connections failed")
	}

	rows = slices.DeleteFunc(
		rows,
		func(row sqlcgen.ListManagedConnectionsRow) bool {
			return !matches(row.Connection.Name)
		},
	)

	page := connectionPage(rows, filter)
	details := make([]Detail, 0, len(page))

	for _, row := range page {
		entry, err := s.source.store.decodeEntry(row.Connection)
		if err != nil {
			return nil, 0, errors.New("decode connection failed")
		}

		details = append(details, managedDetail(row, entry, nil))
	}

	return details, len(rows), nil
}

func connectionPage(
	items []sqlcgen.ListManagedConnectionsRow,
	filter ListFilter,
) []sqlcgen.ListManagedConnectionsRow {
	start := min(max(filter.Offset, 0), len(items))

	items = items[start:]

	return items[:min(max(filter.Limit, 0), len(items))]
}
