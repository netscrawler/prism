package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

func TestAfterRestore(t *testing.T) {
	runID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}

	for _, auditFails := range []bool{false, true} {
		name := "commit"
		if auditFails {
			name = "rollback on audit failure"
		}

		t.Run(name, func(t *testing.T) {
			pool := newRestorePool(t)
			pool.ExpectBegin()
			pool.ExpectQuery("select pg_try_advisory_xact_lock").
				WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
			pool.ExpectExec(
				"delete from sessions.*update api_tokens set revoked_at.*where revoked_at is null.*" +
					"update public_links set revoked_at.*where revoked_at is null.*delete from telegram_link_codes",
			).WillReturnResult(pgxmock.NewResult("DELETE", 1))
			pool.ExpectExec("update runs set state = 'cancelled'.*where state = 'queued'").
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectQuery("update runs set state = 'interrupted'.*where state = 'running'").
				WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"kind",
					"state",
					"report_id",
					"report_name",
					"report_revision",
					"author_id",
					"author_login",
					"cron_id",
					"event_type",
					"scheduled_at",
					"created_at",
					"started_at",
					"finished_at",
					"deadline_at",
					"error_code",
					"error_message",
					"skip_reason",
					"snapshot",
					"data_hash",
					"view_cancel_requested_at",
					"dataset_id", "dataset_version", "dataset_name",
				}).AddRow(
					runID, "telegram", "interrupted", nil, nil, nil, nil, nil, nil,
					nil, nil, time.Now(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
				),
				)
			pool.ExpectExec("update delivery_intents set state = 'unknown'.*and state = 'pending'").
				WithArgs(runID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectQuery("update scheduler_state set desired_revision = desired_revision").
				WillReturnRows(pgxmock.NewRows([]string{
					"desired_revision", "applied_revision", "state",
				}).AddRow(int64(2), int64(1), "pending"))
			pool.ExpectExec("notify scheduler").WillReturnResult(
				pgxmock.NewResult("NOTIFY", 0),
			)

			auditErr := errors.New("audit unavailable")
			insert := pool.ExpectExec("insert into audit_events").WithArgs(
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), "ctl",
				"maintenance.after_restore", "database", "restore", "success",
				[]byte("{}"), pgxmock.AnyArg(),
			)

			if auditFails {
				insert.WillReturnError(auditErr)
				pool.ExpectRollback()
			} else {
				insert.WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectCommit()
			}

			err := afterRestore(t.Context(), pool)
			if auditFails && !errors.Is(err, auditErr) ||
				!auditFails && err != nil {
				t.Fatalf("afterRestore() = %v", err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAfterRestoreWithActiveExecutor(t *testing.T) {
	pool := newRestorePool(t)
	pool.ExpectBegin()
	pool.ExpectQuery("select pg_try_advisory_xact_lock").
		WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(false))
	pool.ExpectRollback()

	err := afterRestore(t.Context(), pool)
	if err == nil ||
		!strings.Contains(err.Error(), "stop all prism instances") {
		t.Fatalf("afterRestore() = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func newRestorePool(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return pool
}
