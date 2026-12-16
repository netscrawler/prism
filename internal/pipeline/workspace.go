package pipeline

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// ErrWorkspaceLimit means intermediate files exhausted the workspace limit.
var ErrWorkspaceLimit = errors.New("run workspace limit exceeded")

func (r *Runner) openWorkspace(runID uuid.UUID) (string, error) {
	dir := r.config.Workdir
	if !r.config.DedicatedWorkdir || runID == uuid.Nil {
		return os.MkdirTemp(dir, "report-run-")
	}

	path := filepath.Join(dir, runID.String())

	return path, os.Mkdir(path, 0o700)
}

func watchWorkspace(
	ctx context.Context,
	path string,
	limit int64,
) (context.Context, func() error) {
	ctx, cancel := context.WithCancelCause(ctx)
	stop := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				done <- nil

				return

			case <-stop:
				done <- nil

				return

			case <-ticker.C:
				if err := checkWorkspace(path, limit); err != nil {
					cancel(err)

					done <- err

					return
				}
			}
		}
	}()

	return ctx, func() error {
		close(stop)

		err := <-done

		cancel(nil)

		if err != nil {
			return err
		}

		return checkWorkspace(path, limit)
	}
}

func checkWorkspace(path string, limit int64) error {
	return filepath.WalkDir(
		path,
		func(_ string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			if err != nil {
				return err
			}

			if !entry.Type().IsRegular() {
				return nil
			}

			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			if err != nil {
				return err
			}

			if info.Size() > limit {
				return ErrWorkspaceLimit
			}

			limit -= info.Size()

			return nil
		},
	)
}
