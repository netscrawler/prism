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
	linkID := uuid.New()

	var token [32]byte

	if _, err := rand.Read(token[:]); err != nil {
		return uuid.Nil, "", fmt.Errorf("generate public link token: %w", err)
	}

	digest := sha256.Sum256(token[:])

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		author, err := auth.MutationPrincipal(ctx, q)
		if err != nil {
			return err
		}

		if !auth.HasPerm(author, auth.PermPublishReports) {
			return auth.ErrPermissionDenied
		}

		report, err := q.LockPublicLinkReport(
			ctx,
			pgtype.UUID{Bytes: id, Valid: true},
		)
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
				AuthorID:    pgtype.UUID{Bytes: author.AccountID, Valid: true},
				AuthorLogin: &author.Login,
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

	return r.q.ListManagedPublicLinks(ctx, reportID)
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

		linkID := pgtype.UUID{Bytes: id, Valid: true}
		revokedAt, err := q.LockManagedPublicLink(ctx, linkID)

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock public link: %w", err)
		}

		if revokedAt.Valid {
			return nil
		}

		if err := q.RevokeManagedPublicLink(
			ctx,
			sqlcgen.RevokeManagedPublicLinkParams{
				ID:     linkID,
				Reason: "manual",
			},
		); err != nil {
			return fmt.Errorf("revoke public link: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action:     "public_link.revoke",
			ObjectType: publicLinkObjectType,
			ObjectKey:  id.String(),
			Result:     audit.ResultSuccess,
		})
	})
}
