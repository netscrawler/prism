package connection

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/cases"
)

// ListFilter ограничивает выдачу по виду и подстроке имени.
type ListFilter struct {
	Kind   Kind
	Query  string
	Limit  int
	Offset int
}

// Mode сообщает, из какого источника сервис читает подключения.
func (s *Service) Mode() Mode {
	return s.source.Mode()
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

	if s.Mode() == ConfigMode {
		items, total := s.listConfig(filter, matches)

		return items, total, nil
	}

	rows, err := s.source.db.store.q.ListConnections(ctx, string(filter.Kind))
	if err != nil {
		return nil, 0, errors.New("list connections failed")
	}

	rows = slices.DeleteFunc(rows, func(row sqlcgen.Connection) bool {
		return !matches(row.Name)
	})

	page := connectionPage(rows, filter)
	details := make([]Detail, 0, len(page))

	for _, row := range page {
		entry, err := s.source.db.store.decodeEntry(row)
		if err != nil {
			return nil, 0, errors.New("decode connection failed")
		}

		details = append(details, connectionDetail(entry, DBMode, nil))
	}

	return details, len(rows), nil
}

func (s *Service) listConfig(
	filter ListFilter,
	matches func(string) bool,
) ([]Detail, int) {
	entries := make([]Entry, 0, len(s.source.config))
	for key, entry := range s.source.config {
		if (filter.Kind == "" || key.kind == filter.Kind) && matches(key.name) {
			entry.ID = pgtype.UUID{Bytes: configConnectionID(key), Valid: true}
			entries = append(entries, entry)
		}
	}

	slices.SortFunc(entries, func(a, b Entry) int {
		if order := cmp.Compare(a.Name, b.Name); order != 0 {
			return order
		}

		return bytes.Compare(a.ID.Bytes[:], b.ID.Bytes[:])
	})

	page := connectionPage(entries, filter)
	details := make([]Detail, 0, len(page))

	for _, entry := range page {
		details = append(details, connectionDetail(entry, ConfigMode, nil))
	}

	return details, len(entries)
}

func connectionPage[T any](items []T, filter ListFilter) []T {
	start := min(max(filter.Offset, 0), len(items))

	items = items[start:]

	return items[:min(max(filter.Limit, 0), len(items))]
}
