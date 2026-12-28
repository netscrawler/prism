package duck

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"
)

// SurrogateKey добавляет хеш или порядковый номер, сохраняя исходный порядок строк.
func (s *Session) SurrogateKey(
	ctx context.Context,
	name, source string,
	input *table.Table,
	column, mode string,
	keys []int,
) (*table.Table, error) {
	sequence := mode == "sequence"
	if len(keys) == 0 || column == "" || strings.ContainsRune(column, 0) ||
		(mode != "" && mode != "hash" && !sequence) {
		return nil, errors.New("duckdb: invalid surrogate key")
	}

	relation := "memory.main." + quoteIdentifier(source)
	fields := make([]string, len(keys))

	for i, index := range keys {
		if index < 0 || index >= len(input.Columns) {
			return nil, errors.New("duckdb: invalid key field")
		}

		c := input.Columns[index]
		if c.Type == table.DateTime || c.Type == table.Duration {
			if _, err := s.comparableType(
				ctx,
				relation,
				input,
				index,
			); err != nil {
				return nil, err
			}
		}

		if sequence {
			fields[i] = quoteIdentifier(c.Name) + " ASC NULLS LAST"
		} else {
			fields[i] = quoteIdentifier(c.Name) + "::VARCHAR"
		}
	}

	alias := quoteIdentifier(column)
	list := strings.Join(fields, ", ")

	var query string

	if sequence {
		indexed, position := indexedRows(relation, input)
		// Уточняем источник позиции, когда новое поле названо так же.
		query = "SELECT * EXCLUDE (" + position + "), row_number() OVER (ORDER BY " +
			list + ", " + position + ") AS " + alias +
			" FROM " + indexed + " AS src ORDER BY src." + position
	} else {
		query = "SELECT *, sha256(json_array(" + list + ")::VARCHAR) AS " + alias + " FROM " + relation
	}

	return s.materialize(ctx, name, query, nil, true)
}
