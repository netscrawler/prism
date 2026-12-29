package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	catalogNameField       = "name"
	catalogDefinitionField = "definition"
)

func catalogDenied(
	ctx context.Context,
	pool *pgxpool.Pool,
	log *slog.Logger,
	object, action string,
) error {
	event := audit.Event{
		Action:     action,
		ObjectType: object,
		Result:     audit.ResultDenied,
	}

	return audit.WriteStandalone(
		ctx,
		pool,
		log,
		event,
		auth.ErrPermissionDenied,
	)
}

func writeCatalog(
	ctx context.Context,
	pool *pgxpool.Pool,
	log *slog.Logger,
	permission auth.Perm,
	event audit.Event,
	write func(*sqlcgen.Queries) error,
) error {
	err := db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			permission,
		); err != nil {
			return err
		}

		if err := write(q); err != nil {
			return err
		}

		event.Result = audit.ResultSuccess

		return audit.Write(ctx, q, event)
	})

	if errors.Is(err, auth.ErrPermissionDenied) {
		return catalogDenied(ctx, pool, log, event.ObjectType, event.Action)
	}

	if _, ok := errors.AsType[*models.VersionConflictError](
		err,
	); ok ||
		errors.Is(err, ErrDatasetInUse) {
		event.Result = audit.ResultConflict

		return audit.WriteStandalone(ctx, pool, log, event, err)
	}

	return err
}

func checkCatalogName(name, description, message string) error {
	if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) ||
		strings.ContainsRune(description, 0) {
		return &auth.ValidationError{
			Field:   catalogNameField,
			Code:    "invalid",
			Message: message,
		}
	}

	return nil
}
