package auth

import (
	"context"
	"fmt"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// LDAPTombstone описывает запрет на повторное создание удалённой AD-учётки.
type LDAPTombstone struct {
	// ID — уникальный идентификатор записи.
	ID uuid.UUID
	// ObjectGUID — неизменяемый идентификатор объекта в AD.
	ObjectGUID uuid.UUID
	// Login — нормализованный логин учётной записи.
	Login string
	// DeletedAt — время удаления учётной записи.
	DeletedAt time.Time
	// DeletedBy — идентификатор администратора, удалившего запись; nil означает отсутствие автора.
	DeletedBy *uuid.UUID
}

// ListLDAPTombstones возвращает страницу запретов и их общее число.
func (a *Admin) ListLDAPTombstones(
	ctx context.Context,
	limit, offset int32,
) ([]LDAPTombstone, int64, error) {
	q := sqlcgen.New(a.pool)

	total, err := q.CountLDAPTombstones(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count LDAP tombstones: %w", err)
	}

	rows, err := q.ListLDAPTombstones(ctx, sqlcgen.ListLDAPTombstonesParams{
		Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list LDAP tombstones: %w", err)
	}

	out := make([]LDAPTombstone, 0, len(rows))
	for _, row := range rows {
		item := LDAPTombstone{
			ID: row.ID.Bytes, ObjectGUID: row.ObjectGuid.Bytes,
			Login: row.Login, DeletedAt: row.DeletedAt.Time,
		}
		if row.DeletedBy.Valid {
			deletedBy := uuid.UUID(row.DeletedBy.Bytes)

			item.DeletedBy = &deletedBy
		}

		out = append(out, item)
	}

	return out, total, nil
}

// DeleteLDAPTombstone снимает запрет и пишет аудит в одной транзакции.
func (a *Admin) DeleteLDAPTombstone(ctx context.Context, id uuid.UUID) error {
	return db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		n, err := q.DeleteLDAPTombstone(
			ctx,
			pgtype.UUID{Bytes: id, Valid: true},
		)
		if err != nil {
			return fmt.Errorf("delete LDAP tombstone: %w", err)
		}

		if n == 0 {
			return models.ErrNotFound
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "ldap_tombstone.delete", ObjectType: "ldap_tombstone",
			ObjectKey: id.String(), Result: audit.ResultSuccess,
		})
	})
}
