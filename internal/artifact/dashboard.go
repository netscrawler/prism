package artifact

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// OpenDashboard открывает файл версии после проверки доступа к отчёту.
func (s *Store) OpenDashboard(path string, size int64) (*os.File, error) {
	if s == nil || filepath.Clean(path) != path ||
		!strings.HasPrefix(path, dashboardDir+string(filepath.Separator)) {
		return nil, ErrUnavailable
	}

	return s.openFile(path, size)
}

// PublishDashboard резервирует квоту и атомарно публикует неизменяемую версию.
func (s *Store) PublishDashboard(
	ctx context.Context,
	version sqlcgen.InsertDashboardVersionParams,
	html []byte,
) error {
	nodeID := version.NodeID
	if !version.ReportID.Valid || !version.RunID.Valid ||
		nodeID == "." || nodeID == ".." || filepath.Base(nodeID) != nodeID {
		return ErrUnavailable
	}

	root, err := os.OpenRoot(s.path)
	if err != nil {
		return fmt.Errorf("open artifact storage: %w", err)
	}
	defer root.Close()

	report := filepath.Join(
		dashboardDir,
		uuid.UUID(version.ReportID.Bytes).String(),
	)
	dir := filepath.Join(report, nodeID)
	runID := uuid.UUID(version.RunID.Bytes).String()
	stage := filepath.Join(tempDir, runID)

	version.HtmlPath = filepath.Join(dir, runID+".html")
	version.SizeBytes = int64(len(html))

	written := false

	var retired []sqlcgen.PruneDashboardVersionsRow

	err = db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, lockErr := q.LockArtifactStorage(ctx); lockErr != nil {
			return fmt.Errorf("lock artifact quota: %w", lockErr)
		}

		exists, checkErr := q.HasDashboardVersion(
			ctx,
			sqlcgen.HasDashboardVersionParams{
				ReportID: version.ReportID,
				NodeID:   nodeID,
				RunID:    version.RunID,
			},
		)
		if checkErr != nil {
			return fmt.Errorf("check dashboard version: %w", checkErr)
		}

		if exists {
			return nil
		}

		var pruneErr error

		retired, pruneErr = pruneDashboards(
			ctx,
			q,
			sqlcgen.PruneDashboardVersionsParams{
				ReportID: version.ReportID, NodeID: &nodeID, ReserveCount: 1,
			},
		)
		if pruneErr != nil {
			return pruneErr
		}

		if _, reserveErr := q.ReserveArtifactStorage(
			ctx,
			sqlcgen.ReserveArtifactStorageParams{
				SizeBytes: version.SizeBytes, MaxBytes: s.maxBytes,
			},
		); reserveErr != nil {
			if errors.Is(reserveErr, pgx.ErrNoRows) {
				return ErrStorageFull
			}

			return fmt.Errorf("reserve dashboard quota: %w", reserveErr)
		}

		if insertErr := q.InsertDashboardVersion(
			ctx,
			version,
		); insertErr != nil {
			return fmt.Errorf("insert dashboard version: %w", insertErr)
		}

		writeErr := writeDashboard(
			root,
			report,
			dir,
			stage,
			version.HtmlPath,
			html,
		)

		written = writeErr == nil

		return writeErr
	})
	if written && err != nil {
		return errors.Join(ErrPublicationUnknown, err)
	}

	if err != nil {
		if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
			return errors.Join(ErrStorageFull, err)
		}

		return err
	}

	for _, entry := range retired {
		if filepath.Clean(entry.HtmlPath) != entry.HtmlPath ||
			!strings.HasPrefix(
				entry.HtmlPath,
				dashboardDir+string(filepath.Separator),
			) {
			continue
		}

		if removeErr := root.Remove(entry.HtmlPath); removeErr != nil &&
			!errors.Is(removeErr, fs.ErrNotExist) {
			slog.WarnContext(ctx, "dashboard file cleanup deferred")
		}
	}

	return nil
}

// CleanupDashboards применяет текущие лимиты и удаляет файлы без метаданных.
func (s *Store) CleanupDashboards(ctx context.Context) error {
	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, lockErr := q.LockArtifactStorage(ctx); lockErr != nil {
			return fmt.Errorf("lock artifact quota: %w", lockErr)
		}

		_, pruneErr := pruneDashboards(
			ctx,
			q,
			sqlcgen.PruneDashboardVersionsParams{},
		)

		return pruneErr
	})
	if err != nil {
		return err
	}

	root, err := os.OpenRoot(s.path)
	if err != nil {
		return fmt.Errorf("open artifact storage: %w", err)
	}
	defer root.Close()

	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, lockErr := q.LockArtifactStorage(ctx); lockErr != nil {
			return fmt.Errorf("lock artifact quota: %w", lockErr)
		}

		paths, listErr := q.ListDashboardPaths(ctx)
		if listErr != nil {
			return fmt.Errorf("list dashboard files: %w", listErr)
		}

		keep := make(map[string]bool, len(paths))
		for _, path := range paths {
			for name := filepath.Clean(path); strings.HasPrefix(name, dashboardDir+string(filepath.Separator)); name = filepath.Dir(name) {
				keep[name] = true
			}
		}

		return removeOrphanTree(root, dashboardDir, keep)
	})
}

func pruneDashboards(
	ctx context.Context,
	q *sqlcgen.Queries,
	filter sqlcgen.PruneDashboardVersionsParams,
) ([]sqlcgen.PruneDashboardVersionsRow, error) {
	retired, err := q.PruneDashboardVersions(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("prune dashboard versions: %w", err)
	}

	var released int64

	for _, entry := range retired {
		released += entry.SizeBytes
	}

	if released != 0 {
		if _, releaseErr := q.ReleaseArtifactStorage(
			ctx,
			released,
		); releaseErr != nil {
			return nil, fmt.Errorf("release dashboard quota: %w", releaseErr)
		}
	}

	return retired, nil
}

func writeDashboard(
	root *os.Root,
	report, dir, stage, path string,
	html []byte,
) (resultErr error) {
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create dashboard directory: %w", err)
	}

	if err := root.MkdirAll(stage, 0o700); err != nil {
		return fmt.Errorf("create dashboard staging directory: %w", err)
	}

	published := false
	defer func() {
		resultErr = errors.Join(resultErr, root.RemoveAll(stage))
		if resultErr != nil && published {
			resultErr = errors.Join(resultErr, root.Remove(path))
		}
	}()

	pending := filepath.Join(stage, "dashboard.html")
	if err := writeFile(root, pending, html); err != nil {
		return fmt.Errorf("write staged dashboard: %w", err)
	}

	if err := root.Rename(pending, path); err != nil {
		return fmt.Errorf("publish dashboard file: %w", err)
	}

	published = true

	return syncDirectories(root, dir, report, dashboardDir)
}
