// Package artifact stores report output on disk and manages its shared quota.
package artifact

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/metrics"
	"prism/internal/pipeline"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrStorageFull means the quota or available disk space was exhausted.
	ErrStorageFull = errors.New("artifact storage full")
	// ErrExpired means the artifact is beyond its retention time.
	ErrExpired = errors.New("artifact expired")
	// ErrUnavailable means the stored file cannot be served.
	ErrUnavailable = errors.New("artifact unavailable")
	// ErrPublicationUnknown means the metadata commit could have succeeded.
	ErrPublicationUnknown = errors.New("artifact publication outcome unknown")
)

const (
	artifactDir  = "artifacts"
	dashboardDir = "dashboards"
	tempDir      = "tmp"
	workDir      = "work"
)

// Store publishes files and their metadata as a batch.
type Store struct {
	pool     db.TxBeginner
	path     string
	maxBytes int64
}

// NewStore uses a dedicated storage directory and the shared PostgreSQL quota.
func NewStore(pool db.TxBeginner, path string, maxBytes int64) *Store {
	return &Store{pool: pool, path: path, maxBytes: maxBytes}
}

// Prepare creates the local storage layout at startup.
func (s *Store) Prepare() error {
	if err := os.MkdirAll(s.path, 0o700); err != nil {
		return fmt.Errorf("create artifact storage: %w", err)
	}

	root, err := os.OpenRoot(s.path)
	if err != nil {
		return fmt.Errorf("open artifact storage: %w", err)
	}
	defer root.Close()

	if err := root.MkdirAll(artifactDir, 0o700); err != nil {
		return fmt.Errorf("create artifact directory: %w", err)
	}

	if err := root.MkdirAll(dashboardDir, 0o700); err != nil {
		return fmt.Errorf("create dashboard directory: %w", err)
	}

	return nil
}

// Workdir returns the parent of the executor's dedicated run directories.
func (s *Store) Workdir() string { return filepath.Join(s.path, workDir) }

// ResetWorkdir removes crash leftovers after the executor takes its lease.
func (s *Store) ResetWorkdir() error {
	root, err := os.OpenRoot(s.path)
	if err != nil {
		return fmt.Errorf("open artifact storage: %w", err)
	}
	defer root.Close()

	if err := root.RemoveAll(workDir); err != nil {
		return fmt.Errorf("remove stale run workspaces: %w", err)
	}

	if err := root.Mkdir(workDir, 0o700); err != nil {
		return fmt.Errorf("create run workspace directory: %w", err)
	}

	return nil
}

// Publish reserves the batch size before writing and commits all metadata together.
func (s *Store) Publish(
	ctx context.Context,
	runID uuid.UUID,
	files []pipeline.Artifact,
	expiresAt time.Time,
) error {
	if len(files) == 0 {
		return nil
	}

	var size int64

	for _, file := range files {
		if int64(len(file.Bytes)) > s.maxBytes-size {
			return ErrStorageFull
		}

		size += int64(len(file.Bytes))
	}

	written := false
	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		_, err := q.ReserveArtifactStorage(
			ctx,
			sqlcgen.ReserveArtifactStorageParams{
				SizeBytes: size,
				MaxBytes:  s.maxBytes,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStorageFull
		}

		if err != nil {
			return fmt.Errorf("reserve artifact quota: %w", err)
		}

		writeErr := s.writeBatch(ctx, q, runID, files, expiresAt)

		written = writeErr == nil

		return writeErr
	})

	if written && err != nil {
		err = errors.Join(ErrPublicationUnknown, err)
	}

	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return errors.Join(ErrStorageFull, err)
	}

	return err
}

func (s *Store) writeBatch(
	ctx context.Context,
	q *sqlcgen.Queries,
	runID uuid.UUID,
	files []pipeline.Artifact,
	expiresAt time.Time,
) (resultErr error) {
	root, err := os.OpenRoot(s.path)
	if err != nil {
		return fmt.Errorf("open artifact storage: %w", err)
	}
	defer root.Close()

	dir := filepath.Join(artifactDir, runID.String())
	stage := filepath.Join(tempDir, runID.String())

	written := make([]string, 0, len(files))
	defer func() {
		resultErr = errors.Join(resultErr, root.RemoveAll(stage))
		// Once COMMIT is attempted, only reconciliation may discard files.
		if resultErr != nil {
			for _, name := range written {
				resultErr = errors.Join(resultErr, root.Remove(name))
			}
		}
	}()

	if err := root.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create run artifact directory: %w", err)
	}

	if err := root.MkdirAll(stage, 0o700); err != nil {
		return fmt.Errorf("create artifact staging directory: %w", err)
	}

	names := downloadNames(files)
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}

		id := file.ID
		if id == uuid.Nil {
			id = uuid.New()
		}

		// Reserve the ID before writing, so a replay cannot replace a committed file.
		if err := q.InsertArtifact(ctx, sqlcgen.InsertArtifactParams{
			ID:          pgtype.UUID{Bytes: id, Valid: true},
			RunID:       pgtype.UUID{Bytes: runID, Valid: true},
			ExportNode:  file.NodeID,
			Format:      string(file.Format),
			Name:        names[i],
			ContentType: file.ContentType,
			SizeBytes:   int64(len(file.Bytes)),
			ExpiresAt:   pgtype.Timestamptz{Time: expiresAt, Valid: true},
		}); err != nil {
			return fmt.Errorf("insert artifact metadata: %w", err)
		}

		pending := filepath.Join(stage, id.String())
		name := filepath.Join(dir, id.String())

		if err := writeFile(root, pending, file.Bytes); err != nil {
			return fmt.Errorf("write staged artifact: %w", err)
		}

		if err := root.Rename(pending, name); err != nil {
			return fmt.Errorf("publish artifact file: %w", err)
		}

		written = append(written, name)
	}

	return syncDirectories(root, dir, artifactDir)
}

func syncDirectories(root *os.Root, names ...string) error {
	for _, name := range names {
		f, err := root.Open(name)
		if err != nil {
			return fmt.Errorf("open artifact directory to sync: %w", err)
		}

		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return fmt.Errorf("sync artifact directory: %w", err)
		}
	}

	return nil
}

func writeFile(root *os.Root, name string, content []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}

	return errors.Join(err, f.Close())
}

// Open serves a file from metadata whose access the caller has already checked.
func (s *Store) Open(
	metadata sqlcgen.Artifact,
	now time.Time,
) (*os.File, error) {
	if !metadata.ExpiresAt.Time.After(now) {
		return nil, ErrExpired
	}

	return s.openFile(
		storedPath(metadata.RunID, metadata.ID),
		metadata.SizeBytes,
	)
}

func (s *Store) openFile(name string, size int64) (*os.File, error) {
	root, err := os.OpenRoot(s.path)
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}
	defer root.Close()

	info, err := root.Lstat(name)
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}

	if !info.Mode().IsRegular() || info.Size() != size {
		return nil, ErrUnavailable
	}

	f, err := root.Open(name)
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}

	return f, nil
}

func storedPath(runID, id pgtype.UUID) string {
	return filepath.Join(
		artifactDir,
		uuid.UUID(runID.Bytes).String(),
		uuid.UUID(id.Bytes).String(),
	)
}

// Cleanup removes expired and unpublished files and releases confirmed free space.
func (s *Store) Cleanup(ctx context.Context) (int64, error) {
	return s.cleanup(ctx, false)
}

// CleanupLive removes expired live dashboard results.
func (s *Store) CleanupLive(ctx context.Context) (int64, error) {
	return s.cleanup(ctx, true)
}

func (s *Store) cleanup(
	ctx context.Context,
	liveOnly bool,
) (removed int64, resultErr error) {
	defer func() { metrics.ObserveArtifactCleanup(removed, resultErr) }()

	root, openErr := os.OpenRoot(s.path)
	if openErr != nil {
		return 0, fmt.Errorf("open artifact storage: %w", openErr)
	}
	defer root.Close()

	var cleanupErr error

	txErr := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, lockErr := q.LockArtifactStorage(ctx); lockErr != nil {
			return fmt.Errorf("lock artifact quota: %w", lockErr)
		}

		rows, listErr := q.ListExpiredArtifacts(ctx, liveOnly)
		if listErr != nil {
			return fmt.Errorf("list expired artifacts: %w", listErr)
		}

		var released int64

		for _, row := range rows {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}

			removeErr := root.Remove(storedPath(row.RunID, row.ID))
			if removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				cleanupErr = errors.Join(cleanupErr, removeErr)

				continue
			}

			if err := q.DeleteArtifact(ctx, row.ID); err != nil {
				return fmt.Errorf("delete expired artifact metadata: %w", err)
			}

			removed++

			released += row.SizeBytes
		}

		if released != 0 {
			if _, releaseErr := q.ReleaseArtifactStorage(
				ctx,
				released,
			); releaseErr != nil {
				return fmt.Errorf("release artifact quota: %w", releaseErr)
			}
		}

		if deleteErr := q.DeleteExpiredLiveResults(ctx); deleteErr != nil {
			return fmt.Errorf("delete expired live results: %w", deleteErr)
		}

		if liveOnly {
			return nil
		}

		paths, err := q.ListArtifactPaths(ctx)
		if err != nil {
			return fmt.Errorf("list artifact paths: %w", err)
		}

		cleanupErr = errors.Join(
			cleanupErr,
			root.RemoveAll(tempDir),
			removeOrphans(root, paths),
			removeOrphanWorkdirs(ctx, root, q),
		)

		return nil
	})
	if txErr != nil {
		return 0, errors.Join(txErr, cleanupErr)
	}

	return removed, cleanupErr
}

func removeOrphanWorkdirs(
	ctx context.Context,
	root *os.Root,
	q *sqlcgen.Queries,
) error {
	entries, err := fs.ReadDir(root.FS(), workDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	active, err := q.ListActiveArtifactWorkdirs(ctx)
	if err != nil {
		return fmt.Errorf("list active artifact workspaces: %w", err)
	}

	keep := make(map[string]bool, len(active))
	for _, id := range active {
		keep[uuid.UUID(id.Bytes).String()] = true
	}

	for _, entry := range entries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return errors.Join(err, ctxErr)
		}

		// This layout belongs to admitted runs with UUIDs.
		id, parseErr := uuid.Parse(entry.Name())
		if parseErr != nil || id.String() != entry.Name() ||
			keep[entry.Name()] {
			continue
		}

		err = errors.Join(
			err,
			root.RemoveAll(filepath.Join(workDir, entry.Name())),
		)
	}

	return err
}

func removeOrphans(root *os.Root, paths []sqlcgen.ListArtifactPathsRow) error {
	keep := make(map[string]bool, len(paths)*2)

	for _, path := range paths {
		name := storedPath(path.RunID, path.ID)

		keep[name] = true
		keep[filepath.Dir(name)] = true
	}

	return removeOrphanTree(root, artifactDir, keep)
}

func removeOrphanTree(root *os.Root, dir string, keep map[string]bool) error {
	// WalkDir never follows symlinks, and skipped directories are removed as a whole.
	return fs.WalkDir(
		root.FS(),
		dir,
		func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			name := filepath.FromSlash(path)
			if path == dir || keep[name] {
				return nil
			}

			if err := root.RemoveAll(name); err != nil {
				return err
			}

			if entry.IsDir() {
				return fs.SkipDir
			}

			return nil
		},
	)
}
