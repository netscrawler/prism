package duck

import (
	"context"
	"database/sql/driver"

	"prism/internal/export/table"
)

// Split заменяет поле списком частей или добавляет список в новое поле outputColumn.
func (s *Session) Split(
	ctx context.Context,
	name, source, column, separator, outputColumn string,
) (*table.Table, error) {
	field := quoteIdentifier(column)
	expr := "string_split(" + field + "::VARCHAR, ?)"
	projection := "* REPLACE (" + expr + " AS " + field + ")"

	if outputColumn != "" {
		projection = "*, " + expr + " AS " + quoteIdentifier(outputColumn)
	}

	return s.materialize(
		ctx,
		name,
		"SELECT "+projection+" FROM memory.main."+quoteIdentifier(source),
		nil,
		false,
		driver.NamedValue{Ordinal: 1, Value: separator},
	)
}
