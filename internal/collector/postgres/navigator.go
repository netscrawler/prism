package postgres

import (
	"context"

	"prism/internal/connection"

	"github.com/jackc/pgx/v5"
)

// Catalog описывает доступные для чтения объекты текущей базы.
type Catalog struct {
	Database string          `json:"database"`
	Objects  []CatalogObject `json:"objects"`
}

type CatalogObject struct {
	Schema      string          `json:"schema"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Description string          `json:"description,omitempty"`
	Columns     []CatalogColumn `json:"columns"`
}

type CatalogColumn struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

const (
	objectsSQL = `
SELECT n.nspname, c.relname,
       CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END,
       coalesce(pg_catalog.obj_description(c.oid, 'pg_class'), ''),
       pg_catalog.json_agg(pg_catalog.json_build_object(
           'name', a.attname, 'type', pg_catalog.format_type(a.atttypid, a.atttypmod),
           'description', pg_catalog.col_description(c.oid, a.attnum)
       ) ORDER BY a.attnum)
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid
WHERE c.relkind IN ('r','p','v','m','f') AND a.attnum>0 AND NOT a.attisdropped
AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
AND pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT')
GROUP BY n.nspname, c.oid, c.relname, c.relkind
ORDER BY n.nspname IN ('pg_catalog','information_schema'), n.nspname, c.relname`
)

// ReadCatalog получает структуру без чтения строк пользовательских таблиц.
func ReadCatalog(ctx context.Context, entry connection.Entry) (Catalog, error) {
	var catalog Catalog

	err := withCatalog(ctx, entry, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT pg_catalog.current_database()").
			Scan(&catalog.Database); err != nil {
			return err
		}

		rows, err := tx.Query(ctx, objectsSQL)
		if err != nil {
			return err
		}

		catalog.Objects, err = pgx.CollectRows(
			rows,
			pgx.RowToStructByPos[CatalogObject],
		)

		return err
	})

	return catalog, err
}
