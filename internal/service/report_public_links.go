package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/params"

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

// IssuedLink содержит однократно возвращаемые данные публикации.
type IssuedLink struct {
	ID      uuid.UUID
	Token   string
	Outputs []models.PublicOutput
}

// CreatePublicLink создаёт ссылку и единственный раз возвращает исходный токен.
func (w *ReportWriter) CreatePublicLink(
	ctx context.Context,
	id uuid.UUID,
	expires *time.Time,
) (IssuedLink, error) {
	var outputs []models.PublicOutput

	linkID := uuid.New()

	var token [32]byte

	if _, err := rand.Read(token[:]); err != nil {
		return IssuedLink{}, fmt.Errorf("generate public link token: %w", err)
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

		if _, policyErr := checkReportPolicy(
			ctx,
			q,
			report.ID,
			true,
		); policyErr != nil {
			return policyErr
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

		seen := make(map[layout.Format]bool)
		for _, output := range publicOutputs(definition.Nodes) {
			if !seen[output.Format] {
				outputs = append(outputs, output)
				seen[output.Format] = true
			}
		}

		if len(outputs) == 0 {
			return models.ErrNotFound
		}

		raw, err := json.Marshal(outputs)
		if err != nil {
			return err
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
				Outputs:     raw,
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
		return IssuedLink{}, err
	}

	return IssuedLink{
		ID:      linkID,
		Token:   base64.RawURLEncoding.EncodeToString(token[:]),
		Outputs: outputs,
	}, nil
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

	reportID := accessUUID(id)

	ctx = auth.WithPrincipal(ctx, p)

	if _, err := checkReportPolicy(
		ctx,
		r.q,
		reportID,
		true,
	); err != nil {
		return nil, err
	}

	return r.q.ListManagedPublicLinks(ctx, sqlcgen.ListManagedPublicLinksParams{
		ReportID: reportID, Actor: accessActor(ctx),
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

		linkID := pgtype.UUID{Bytes: id, Valid: true}
		link, err := q.LockManagedPublicLink(ctx, linkID)

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock public link: %w", err)
		}

		if _, err := checkReportPolicy(
			ctx,
			q,
			link.ReportID,
			true,
		); err != nil {
			return err
		}

		if link.RevokedAt.Valid {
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
