package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

type readinessDB interface {
	Ping(context.Context) error
	QueryRow(context.Context, string, ...any) pgx.Row
}

func checkReadiness(
	ctx context.Context,
	db readinessDB,
	storagePath string,
	workerReady, schedulerReady bool,
) error {
	if !workerReady {
		return errors.New("run executor is not ready")
	}

	if !schedulerReady {
		return errors.New("scheduler is not ready")
	}

	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	if err := checkSchemaVersion(ctx, db); err != nil {
		return err
	}

	return checkStorageWritable(storagePath)
}

func checkStorageWritable(path string) error {
	if path == "" {
		return errors.New("storage is not configured")
	}

	probe, err := os.CreateTemp(path, ".prism-readiness-*")
	if err != nil {
		return fmt.Errorf("open storage write probe: %w", err)
	}

	_, writeErr := probe.WriteString("ok")

	probeErr := errors.Join(writeErr, probe.Close(), os.Remove(probe.Name()))
	if probeErr != nil {
		return fmt.Errorf("complete storage write probe: %w", probeErr)
	}

	return nil
}
