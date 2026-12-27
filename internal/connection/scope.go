package connection

import (
	"context"
	"strings"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	reportPrefix = "@report:"
)

// Scope указывает контекст ссылки. Сами идентификаторы прав не дают.
type Scope struct {
	ReportID, DraftID, ActorID uuid.UUID
}

type scopeKey struct{}

func WithScope(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

func ScopeFrom(ctx context.Context) Scope {
	scope, ok := ctx.Value(scopeKey{}).(Scope)
	if !ok {
		return Scope{}
	}

	return scope
}

func IsLocal(name string) bool { return strings.HasPrefix(name, reportPrefix) }

func scopeID(
	id uuid.UUID,
) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: id != uuid.Nil}
}

// CheckScope дополняет обычную проверку права использования проверкой области.
func CheckScope(ctx context.Context, q *sqlcgen.Queries, name string) error {
	return checkScope(ctx, q, name, false, true)
}

// CheckRunScope проверяет автора версии независимо от прав инициатора на отчёт.
func CheckRunScope(ctx context.Context, q *sqlcgen.Queries, name string) error {
	return checkScope(ctx, q, name, true, true)
}

func checkScope(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
	execution, requireUse bool,
) error {
	if !IsLocal(name) {
		return nil
	}

	scope := ScopeFrom(ctx)
	if scope.ActorID == uuid.Nil ||
		scope.ReportID == uuid.Nil && scope.DraftID == uuid.Nil {
		return ErrNotFound
	}

	ok, err := q.CheckConnectionScope(ctx, sqlcgen.CheckConnectionScopeParams{
		Name:       name,
		ReportID:   scopeID(scope.ReportID),
		DraftID:    scopeID(scope.DraftID),
		Actor:      scopeID(scope.ActorID),
		Execution:  execution,
		RequireUse: requireUse,
	})
	if err != nil {
		return err
	}

	if !ok {
		return ErrNotFound
	}

	return nil
}

// TouchDraft продлевает только живой черновик того же автора и отчёта.
func TouchDraft(ctx context.Context, q *sqlcgen.Queries) error {
	s := ScopeFrom(ctx)
	if s.DraftID == uuid.Nil {
		return nil
	}

	return q.TouchDraftConnections(ctx, sqlcgen.TouchDraftConnectionsParams{
		Actor:    scopeID(s.ActorID),
		DraftID:  scopeID(s.DraftID),
		ReportID: scopeID(s.ReportID),
	})
}

// BindDraft закрепляет проверенные ссылки в транзакции записи отчёта.
func BindDraft(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID uuid.UUID,
	names []string,
) error {
	s := ScopeFrom(ctx)
	if s.DraftID == uuid.Nil {
		return nil
	}

	if s.ActorID == uuid.Nil || reportID == uuid.Nil ||
		s.ReportID != uuid.Nil && s.ReportID != reportID {
		return ErrNotFound
	}

	err := q.BindDraftConnections(ctx, sqlcgen.BindDraftConnectionsParams{
		TargetID: scopeID(reportID),
		Names:    names,
		Actor:    scopeID(s.ActorID),
		DraftID:  scopeID(s.DraftID),
		ReportID: scopeID(s.ReportID),
	})
	if err != nil {
		return err
	}

	bound := WithScope(ctx, Scope{ActorID: s.ActorID, ReportID: reportID})
	for _, name := range names {
		if err := CheckScope(bound, q, name); err != nil {
			return err
		}
	}

	return discardDraft(ctx, q, s)
}

func (s *Service) DiscardDraft(ctx context.Context) error {
	scope := ScopeFrom(ctx)
	if scope.DraftID == uuid.Nil {
		return ErrInvalidMutation
	}

	if scope.ActorID == uuid.Nil ||
		scopeID(scope.ActorID) != connectionActor(ctx) {
		return ErrNotFound
	}

	return discardDraft(ctx, s.source.store.q, scope)
}

func discardDraft(ctx context.Context, q *sqlcgen.Queries, s Scope) error {
	return q.DiscardDraftConnections(ctx, sqlcgen.DiscardDraftConnectionsParams{
		Actor:    scopeID(s.ActorID),
		DraftID:  scopeID(s.DraftID),
		ReportID: scopeID(s.ReportID),
	})
}
