package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/params"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrPublicLinkInactiveReport означает, что отчёт выключен или архивирован.
	ErrPublicLinkInactiveReport = errors.New("report is inactive")
	// ErrPublicLinkExpiry означает, что указанный срок уже истёк.
	ErrPublicLinkExpiry = errors.New("expiry has passed")
	// ErrPublicLinkMissingParameters означает, что запуск требует явных параметров.
	ErrPublicLinkMissingParameters = errors.New(
		"report requires explicit parameters",
	)
)

// CreatePublicLink создаёт ссылку и единственный раз возвращает исходный токен.
func (w *ReportWriter) CreatePublicLink(
	ctx context.Context,
	id uuid.UUID,
	expires *time.Time,
) (uuid.UUID, string, error) {
	return w.createPublicLink(ctx, sqlcgen.LockPublicLinkReportParams{
		ReportID: pgtype.UUID{Bytes: id, Valid: true},
	}, expires)
}

// CreatePublicLinkFromCLI создаёт ссылку на отчёт по имени от оператора ctl.
func (w *ReportWriter) CreatePublicLinkFromCLI(
	ctx context.Context,
	name string,
	expires *time.Time,
) (uuid.UUID, string, error) {
	return w.createPublicLink(ctx, sqlcgen.LockPublicLinkReportParams{
		ReportName: &name,
	}, expires)
}

func (w *ReportWriter) createPublicLink(
	ctx context.Context,
	lookup sqlcgen.LockPublicLinkReportParams,
	expires *time.Time,
) (uuid.UUID, string, error) {
	linkID := uuid.New()

	var token [32]byte

	if _, err := rand.Read(token[:]); err != nil {
		return uuid.Nil, "", fmt.Errorf("generate public link token: %w", err)
	}

	digest := sha256.Sum256(token[:])

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		var authorID pgtype.UUID

		actor, _ := audit.ActorFrom(ctx)
		authorLogin := actor.Login

		if lookup.ReportName == nil {
			author, err := auth.MutationPrincipal(ctx, q)
			if err != nil {
				return err
			}

			if !auth.HasPerm(author, auth.PermPublishReports) {
				return auth.ErrPermissionDenied
			}

			authorID = pgtype.UUID{Bytes: author.AccountID, Valid: true}
			authorLogin = author.Login
		} else if actor.Method != audit.MethodCtl {
			return auth.ErrPermissionDenied
		}

		report, err := q.LockPublicLinkReport(ctx, lookup)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock report for public link: %w", err)
		}

		if !report.Active || report.Archived {
			return ErrPublicLinkInactiveReport
		}

		definition, err := dsl.Parse(report.Dsl)
		if err != nil {
			return fmt.Errorf("parse report for public link: %w", err)
		}

		if params.RequiresRequest(definition.Parameters) {
			return ErrPublicLinkMissingParameters
		}

		var expiry pgtype.Timestamptz

		if expires != nil {
			if !expires.After(time.Now()) {
				return ErrPublicLinkExpiry
			}

			expiry = pgtype.Timestamptz{Time: *expires, Valid: true}
		}

		if err := q.InsertManagedPublicLink(
			ctx,
			sqlcgen.InsertManagedPublicLinkParams{
				ID: pgtype.UUID{
					Bytes: linkID,
					Valid: true,
				},
				ReportID:    report.ID,
				TokenHash:   digest[:],
				AuthorID:    authorID,
				AuthorLogin: &authorLogin,
				ExpiresAt:   expiry,
			},
		); err != nil {
			return fmt.Errorf("insert public link: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action:     "public_link.create",
			ObjectType: publicLinkObjectType,
			ObjectKey:  linkID.String(),
			Result:     audit.ResultSuccess,
			Details:    map[string]any{"report_id": uuid.UUID(report.ID.Bytes)},
		})
	})
	if err != nil {
		return uuid.Nil, "", err
	}

	return linkID, base64.RawURLEncoding.EncodeToString(token[:]), nil
}

// ListPublicLinks возвращает метаданные ссылок без токенов и хешей.
func (r *ReportReader) ListPublicLinks(
	ctx context.Context,
	p auth.Principal,
	id uuid.UUID,
) ([]sqlcgen.ListManagedPublicLinksRow, error) {
	if !auth.HasPerm(p, auth.PermReportsWrite) {
		return nil, auth.ErrPermissionDenied
	}

	reportID := pgtype.UUID{Bytes: id, Valid: true}
	if _, err := r.q.GetReportForValidation(ctx, reportID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrNotFound
		}

		return nil, fmt.Errorf("get linked report: %w", err)
	}

	return r.q.ListManagedPublicLinks(ctx, sqlcgen.ListManagedPublicLinksParams{
		ReportID: reportID,
	})
}

// ListPublicLinksFromCLI читает метаданные ссылок с необязательным фильтром по отчёту.
func (r *ReportReader) ListPublicLinksFromCLI(
	ctx context.Context,
	name *string,
) ([]sqlcgen.ListManagedPublicLinksRow, error) {
	return r.q.ListManagedPublicLinks(ctx, sqlcgen.ListManagedPublicLinksParams{
		ReportName: name,
	})
}

// RevokePublicLink сохраняет время первого отзыва и записывает событие аудита.
func (w *ReportWriter) RevokePublicLink(
	ctx context.Context,
	id uuid.UUID,
) error {
	return db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		_, err := revokePublicLink(ctx, q, id)

		return err
	})
}

// RevokePublicLinkFromCLI отзывает ссылку от имени оператора ctl.
func (w *ReportWriter) RevokePublicLinkFromCLI(
	ctx context.Context,
	id uuid.UUID,
) (bool, error) {
	actor, _ := audit.ActorFrom(ctx)
	if actor.Method != audit.MethodCtl {
		return false, auth.ErrPermissionDenied
	}

	var revoked bool

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		var err error

		revoked, err = revokePublicLink(ctx, q, id)

		return err
	})

	return revoked && err == nil, err
}

func revokePublicLink(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (bool, error) {
	linkID := pgtype.UUID{Bytes: id, Valid: true}
	revokedAt, err := q.LockManagedPublicLink(ctx, linkID)

	if errors.Is(err, pgx.ErrNoRows) {
		return false, models.ErrNotFound
	}

	if err != nil {
		return false, fmt.Errorf("lock public link: %w", err)
	}

	if revokedAt.Valid {
		return false, nil
	}

	if err := q.RevokeManagedPublicLink(
		ctx,
		sqlcgen.RevokeManagedPublicLinkParams{
			ID:     linkID,
			Reason: "manual",
		},
	); err != nil {
		return false, fmt.Errorf("revoke public link: %w", err)
	}

	return true, audit.Write(ctx, q, audit.Event{
		Action:     "public_link.revoke",
		ObjectType: publicLinkObjectType,
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
	})
}
