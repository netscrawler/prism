// Package service реализует операции над отчётами и скриптами.
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"prism/internal/artifact"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	publicLinkObjectType            = "public_link"
	publicLinkRevokedByAuthorAccess = "author_access_revoked"
)

// ReportGenerator исполняет отчёт по публичной ссылке с проверкой при выделении слота.
type ReportGenerator func(context.Context, models.Report, runqueue.PublicAdmission) (models.Data, error)

// PublicLinkRateLimitError сообщает интервал повтора запроса по ссылке.
type PublicLinkRateLimitError struct {
	RetryAfter time.Duration
}

func (e *PublicLinkRateLimitError) Error() string { return "public link rate limit exceeded" }

// Report проверяет публичные ссылки и запускает отчёты.
type Report struct {
	pool      *pgxpool.Pool
	artifacts *artifact.Store
	gen       ReportGenerator
	limiter   *auth.PublicLinkLimiter
	running   sync.Map
}

// NewReport создаёт сервис получения отчёта по публичной ссылке.
func NewReport(
	pool *pgxpool.Pool,
	artifacts *artifact.Store,
	gen ReportGenerator,
) *Report {
	return &Report{
		pool:      pool,
		artifacts: artifacts,
		gen:       gen,
		limiter:   auth.NewPublicLinkLimiter(),
	}
}

// GenerateReport возвращает сохранённый дашборд или запускает отчёт по публичной ссылке.
// allow проверяет лимит IP для генерации и неизвестных токенов, если задан.
func (r *Report) GenerateReport(
	ctx context.Context,
	hash [32]byte,
	req PublicRequest,
	allow func() error,
) (PublicReport, error) {
	link, report, err := r.lookupPublicReport(ctx, hash)
	if err != nil {
		if errors.Is(err, models.ErrNotFound) && allow != nil {
			if limitErr := allow(); limitErr != nil {
				return PublicReport{}, limitErr
			}
		}

		return PublicReport{}, err
	}

	downloads, err := selectPublicOutput(link, &report, req)
	if err != nil {
		return PublicReport{}, err
	}

	if len(downloads) > 0 {
		return PublicReport{Downloads: downloads}, nil
	}

	output := &report.PublicOutputs[0]
	if output.Format == layout.FormatHTML {
		saved, openErr := r.openPublicDashboard(
			ctx,
			link,
			report.Revision,
			output.NodeID,
		)
		if link.Legacy || !errors.Is(openErr, ErrNoDashboardVersion) {
			return saved, openErr
		}
	}

	if req.Content {
		output.Format = layout.FormatHTML
	}

	if allow != nil {
		if err := allow(); err != nil {
			return PublicReport{}, err
		}
	}

	return r.generateLimited(ctx, link, report)
}

func (r *Report) lookupPublicReport(
	ctx context.Context,
	hash [32]byte,
) (sqlcgen.PublicLink, models.Report, error) {
	link, err := sqlcgen.New(r.pool).GetPublicLinkByHash(ctx, hash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return link, models.Report{}, models.ErrNotFound
	}

	if err != nil {
		return link, models.Report{}, fmt.Errorf("lookup public link: %w", err)
	}

	report, err := r.publicReport(ctx, link)

	return link, report, err
}

func (r *Report) generateLimited(
	ctx context.Context,
	link sqlcgen.PublicLink,
	report models.Report,
) (PublicReport, error) {
	id := uuid.UUID(link.ID.Bytes)
	if _, busy := r.running.LoadOrStore(id, struct{}{}); busy {
		return PublicReport{}, &PublicLinkRateLimitError{
			RetryAfter: time.Second,
		}
	}

	defer r.running.Delete(id)

	if ok, retry := r.limiter.Allow(id); !ok {
		return PublicReport{}, &PublicLinkRateLimitError{RetryAfter: retry}
	}

	data, generateErr := r.generatePublic(ctx, link, report)

	current, err := r.publicReport(ctx, link)
	if err != nil {
		return PublicReport{}, err
	}

	if generateErr != nil {
		return PublicReport{}, generateErr
	}

	if current.Revision != report.Revision {
		return PublicReport{}, runqueue.ErrPublicReportChanged
	}

	return PublicReport{Data: data}, nil
}

func (r *Report) generatePublic(
	ctx context.Context,
	link sqlcgen.PublicLink,
	report models.Report,
) (models.Data, error) {
	return r.gen(
		ctx,
		report,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			current, err := lockPublicReport(ctx, q, link)
			if err != nil {
				return err
			}

			if current.Revision != report.Revision {
				return runqueue.ErrPublicReportChanged
			}

			if report.DatasetActor != uuid.Nil {
				return checkPublicDatasets(ctx, q, &report)
			}

			return nil
		},
	)
}

func (r *Report) publicReport(
	ctx context.Context,
	link sqlcgen.PublicLink,
) (models.Report, error) {
	var (
		report models.Report
		denied error
	)

	err := db.ExecTx(ctx, r.pool, func(q *sqlcgen.Queries) error {
		current, err := lockPublicReport(ctx, q, link)
		if errors.Is(err, models.ErrLinkExpired) {
			// Сохраняем отзыв обнаруженной недействительной ссылки.
			denied = err

			return nil
		}

		if err != nil {
			return err
		}

		report = models.Report{
			ID:       link.ReportID.Bytes,
			Name:     current.Name,
			DSL:      current.Dsl,
			Revision: current.Revision,
			Active:   current.Active,
		}

		return checkPublicDatasets(ctx, q, &report)
	})
	if err != nil {
		return models.Report{}, err
	}

	return report, denied
}

func lockPublicReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	link sqlcgen.PublicLink,
) (sqlcgen.LockPublicRunReportRow, error) {
	// Порядок блокировок совпадает с администрированием и архивированием.
	authorErr := auth.LockPublicLinkAuthor(ctx, q, link.AuthorID)
	if authorErr != nil && !errors.Is(authorErr, auth.ErrPermissionDenied) &&
		!errors.Is(authorErr, auth.ErrLDAPUnavailable) {
		return sqlcgen.LockPublicRunReportRow{}, authorErr
	}

	report, err := q.LockPublicRunReport(ctx, link.ReportID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.LockPublicRunReportRow{}, err
	}

	status, statusErr := q.LockPublicLinkForGeneration(ctx, link.ID)
	if errors.Is(statusErr, pgx.ErrNoRows) {
		return sqlcgen.LockPublicRunReportRow{}, models.ErrLinkExpired
	}

	if statusErr != nil {
		return sqlcgen.LockPublicRunReportRow{}, statusErr
	}

	if status.RevokedAt.Valid ||
		status.ExpiresAt.Valid && !status.ExpiresAt.Time.After(time.Now()) {
		return sqlcgen.LockPublicRunReportRow{}, models.ErrLinkExpired
	}

	if errors.Is(authorErr, auth.ErrPermissionDenied) {
		if revokeErr := q.RevokeManagedPublicLink(
			ctx,
			sqlcgen.RevokeManagedPublicLinkParams{
				ID:     link.ID,
				Reason: publicLinkRevokedByAuthorAccess,
			},
		); revokeErr != nil {
			return sqlcgen.LockPublicRunReportRow{}, revokeErr
		}

		system := audit.WithActor(ctx, audit.Actor{Method: audit.MethodSystem})
		if auditErr := audit.Write(system, q, audit.Event{
			Action:     "public_link.revoke",
			ObjectType: publicLinkObjectType,
			ObjectKey:  uuid.UUID(link.ID.Bytes).String(),
			Result:     audit.ResultSuccess,
			Details: map[string]any{
				"reason": publicLinkRevokedByAuthorAccess,
			},
		}); auditErr != nil {
			return sqlcgen.LockPublicRunReportRow{}, auditErr
		}

		return sqlcgen.LockPublicRunReportRow{}, models.ErrLinkExpired
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.LockPublicRunReportRow{}, models.ErrLinkExpired
	}

	return report, authorErr
}

// Вызывается под блокировкой отчёта при чтении, допуске и перед выдачей.
func checkPublicDatasets(
	ctx context.Context,
	q *sqlcgen.Queries,
	report *models.Report,
) error {
	definition, err := dsl.Parse(report.DSL)
	if err != nil {
		return err
	}

	snap := pipeline.Snapshot{DSL: definition}
	nodes, err := snap.ReportDatasets("")

	if err != nil || len(nodes) == 0 {
		return err
	}

	if report.DatasetActor == uuid.Nil {
		version, versionErr := q.CurrentRunReportVersion(
			ctx,
			accessUUID(report.ID),
		)
		if errors.Is(versionErr, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if versionErr != nil {
			return versionErr
		}

		report.DatasetActor = version.AuthorID.Bytes
	}

	return store.CheckReportDatasets(
		ctx,
		q,
		report.DatasetActor,
		nodes,
		definition.Parameters,
	)
}
