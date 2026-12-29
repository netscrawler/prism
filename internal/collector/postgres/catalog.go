package postgres

import (
	"context"
	"errors"
	"time"

	"prism/internal/connection"

	"github.com/jackc/pgx/v5"
)

const (
	relationsSQL = `
WITH suggestions AS (
 SELECT n.nspname::text AS label, pg_catalog.quote_ident(n.nspname) AS insertion,
        n.nspname AS namespace, 0 AS priority
 FROM pg_catalog.pg_namespace n
 WHERE $1::text = '' AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 UNION ALL
 SELECT CASE WHEN $1 = '' AND NOT pg_catalog.pg_table_is_visible(c.oid)
             THEN n.nspname || '.' ELSE '' END || c.relname,
        CASE WHEN $1 = '' AND NOT pg_catalog.pg_table_is_visible(c.oid)
             THEN pg_catalog.quote_ident(n.nspname) || '.' ELSE '' END || pg_catalog.quote_ident(c.relname),
        n.nspname, 1
 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE ($1 = '' OR n.nspname = $1) AND c.relkind IN ('r','p','v','m','f')
 AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 AND pg_catalog.has_any_column_privilege(c.oid, 'SELECT')
)
SELECT label, insertion FROM suggestions
WHERE pg_catalog.left(label, pg_catalog.length($2::text)) = $2
ORDER BY namespace IN ('pg_catalog','information_schema'), priority, label LIMIT 50`

	columnsSQL = `
SELECT a.attname, pg_catalog.quote_ident(a.attname)
FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE c.relname=$2 AND c.relkind IN ('r','p','v','m','f')
AND (n.nspname=$1 OR ($1::text='' AND pg_catalog.pg_table_is_visible(c.oid)))
AND a.attnum>0 AND NOT a.attisdropped
AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
AND pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT')
AND pg_catalog.left(a.attname, pg_catalog.length($3::text)) = $3
ORDER BY a.attnum LIMIT 50`
)

func withCatalog(
	ctx context.Context, entry connection.Entry,
	read func(context.Context, pgx.Tx) error,
) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	c := New()

	defer c.Close()

	target, release, err := c.acquireSnapshot(ctx, entry)
	if err != nil {
		return errors.New("postgres connection unavailable")
	}
	defer release()

	ctx, stop := context.WithTimeout(ctx, target.timeout)

	defer stop()

	tx, err := target.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return errors.New("postgres transaction unavailable")
	}

	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil && err == nil {
			err = errors.New("postgres rollback failed")
		}
	}()

	if err = read(ctx, tx); err != nil {
		return errors.New("postgres catalog unavailable")
	}

	return nil
}

func (s completionContext) catalog(
	ctx context.Context,
	entry connection.Entry,
) ([]CompletionItem, error) {
	var items []CompletionItem

	sql, args := columnsSQL, []any{s.schema, s.table, s.prefix}
	if s.relations {
		sql, args = relationsSQL, []any{s.schema, s.prefix}
	}

	err := withCatalog(ctx, entry, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}

		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CompletionItem])

		return err
	})

	return items, err
}
