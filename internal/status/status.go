// Package status собирает безопасный снимок состояния сервиса.
package status

import (
	"context"
	"errors"
	"sync"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/cleanup"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/postgres"
)

// BuildVersion — версия, переданная бинарнику при сборке.
type BuildVersion string

// Database поддерживает запросы диагностики и отдельную проверку доступности.
type Database interface {
	sqlcgen.DBTX
	Ping(context.Context) error
}

// Collector собирает диагностику из основной БД и фоновых задач процесса.
type Collector struct {
	db          Database
	version     BuildVersion
	ldap        *auth.LDAPSync
	workerReady func() bool
	cleanup     *cleanup.Scheduler
}

// New подключает источники диагностики. При выключенном LDAP syncer равен nil.
func New(
	db Database,
	version BuildVersion,
	syncer *auth.LDAPSync,
	workerReady func() bool,
	cleanups *cleanup.Scheduler,
) *Collector {
	return &Collector{
		db:          db,
		version:     version,
		ldap:        syncer,
		workerReady: workerReady,
		cleanup:     cleanups,
	}
}

// Snapshot содержит только сведения, разрешённые для выдачи в system/status.
type Snapshot struct {
	BuildVersion BuildVersion                    `json:"build_version"`
	Time         time.Time                       `json:"time"`
	Database     databaseStatus                  `json:"database"`
	Schema       schemaStatus                    `json:"schema"`
	LDAP         ldapStatus                      `json:"ldap"`
	Worker       workerStatus                    `json:"worker"`
	Queue        queueStatus                     `json:"queue"`
	Scheduler    schedulerStatus                 `json:"scheduler"`
	Artifacts    artifactStatus                  `json:"artifacts"`
	Connections  connectionsStatus               `json:"connections"`
	Cleanup      map[cleanup.Kind]cleanup.Result `json:"cleanup"`
}

type databaseStatus struct {
	Available bool   `json:"available"`
	ErrorCode string `json:"error_code,omitempty"`
}

type schemaStatus struct {
	Version   *int   `json:"version"`
	ErrorCode string `json:"error_code,omitempty"`
}

type ldapStatus struct {
	Configured    bool       `json:"configured"`
	LastSuccess   *time.Time `json:"last_success"`
	LastErrorCode *string    `json:"last_error_code"`
}

type workerStatus struct {
	Ready bool `json:"ready"`
}

type queueStatus struct {
	Length    *int64 `json:"length"`
	ErrorCode string `json:"error_code,omitempty"`
}

type schedulerStatus struct {
	DesiredRevision *int64   `json:"desired_revision"`
	AppliedRevision *int64   `json:"applied_revision"`
	State           *string  `json:"state"`
	LagSeconds      *float64 `json:"lag_seconds"`
	LastErrorCode   *string  `json:"last_error_code"`
	ErrorCode       string   `json:"error_code,omitempty"`
}

type artifactStatus struct {
	UsedBytes   *int64     `json:"used_bytes"`
	LastCleanup *time.Time `json:"last_cleanup"`
	ErrorCode   string     `json:"error_code,omitempty"`
}

type connectionsStatus struct {
	Source    string `json:"source"`
	Count     *int64 `json:"count"`
	ErrorCode string `json:"error_code,omitempty"`
}

// Collect выполняет независимые запросы с отдельными двухсекундными таймаутами.
func (c *Collector) Collect(ctx context.Context) Snapshot {
	result := Snapshot{
		BuildVersion: c.version,
		Time:         time.Now().UTC(),
		LDAP:         ldapStatus{Configured: c.ldap != nil},
		Worker:       workerStatus{Ready: c.workerReady()},
		Connections:  connectionsStatus{Source: "db"},
	}

	if c.cleanup != nil {
		result.Cleanup = c.cleanup.Snapshot()
		if run, ok := result.Cleanup[cleanup.Artifacts]; ok {
			result.Artifacts.LastCleanup = &run.FinishedAt
		}
	} else {
		result.Cleanup = make(map[cleanup.Kind]cleanup.Result)
	}

	if result.BuildVersion == "" {
		result.BuildVersion = "unknown"
	}

	if c.ldap != nil {
		lastSuccess, lastErrorCode := c.ldap.SyncStatus()
		if !lastSuccess.IsZero() {
			result.LDAP.LastSuccess = new(lastSuccess.UTC())
		}

		if lastErrorCode != "" {
			result.LDAP.LastErrorCode = &lastErrorCode
		}
	}

	q := sqlcgen.New(c.db)

	var probes sync.WaitGroup

	for _, check := range []func(context.Context){
		func(ctx context.Context) {
			err := c.db.Ping(ctx)

			result.Database.Available = err == nil
			result.Database.ErrorCode = errorCode(ctx, err)
		},
		func(ctx context.Context) {
			version, err := postgres.SchemaVersion(ctx, c.db)

			result.Schema.Version, result.Schema.ErrorCode = probeValue(ctx, version, err)
		},
		func(ctx context.Context) {
			length, err := q.CountQueuedRuns(ctx)

			result.Queue.Length, result.Queue.ErrorCode = probeValue(ctx, length, err)
		},
		func(ctx context.Context) {
			row, err := q.GetSchedulerState(ctx)
			if err != nil {
				result.Scheduler.ErrorCode = errorCode(ctx, err)

				return
			}

			result.Scheduler = schedulerSnapshot(row, result.Time)
		},
		func(ctx context.Context) {
			used, err := q.ArtifactStorageUsedBytes(ctx)

			result.Artifacts.UsedBytes, result.Artifacts.ErrorCode = probeValue(ctx, used, err)
		},
		func(ctx context.Context) {
			stats, err := q.GetConnectionStats(ctx)

			result.Connections.Count, result.Connections.ErrorCode = probeValue(ctx, stats.Total, err)
		},
	} {
		probes.Go(func() {
			attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()

			check(attempt)
		})
	}

	probes.Wait()

	return result
}

func probeValue[T any](ctx context.Context, value T, err error) (*T, string) {
	if err != nil {
		return nil, errorCode(ctx, err)
	}

	return &value, ""
}

func errorCode(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded),
		errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	default:
		return "unavailable"
	}
}

func schedulerSnapshot(
	row sqlcgen.SchedulerState,
	now time.Time,
) schedulerStatus {
	var lag float64

	switch row.State {
	case "pending", "error":
		lag = max(0, now.Sub(row.UpdatedAt.Time).Seconds())
	case "applied":
	default:
		return schedulerStatus{ErrorCode: "unavailable"}
	}

	result := schedulerStatus{
		DesiredRevision: &row.DesiredRevision,
		AppliedRevision: &row.AppliedRevision,
		State:           &row.State,
		LagSeconds:      &lag,
	}

	if row.ErrorCode != nil {
		switch *row.ErrorCode {
		case "load_failed", "invalid_cron", "apply_failed":
			result.LastErrorCode = row.ErrorCode
		default:
			result.LastErrorCode = new("unknown")
		}
	}

	return result
}
