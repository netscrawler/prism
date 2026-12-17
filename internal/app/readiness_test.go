package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/auth/ldap/ldaptest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestReadiness(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		noWorker   bool
		noSchedule bool
		dbDown     bool
		badSchema  bool
		noStorage  bool
		badStorage bool
	}{
		{name: "dependencies ready"},
		{name: "no executor lease", noWorker: true},
		{name: "scheduler not loaded", noSchedule: true},
		{name: "database unreachable", dbDown: true},
		{name: "schema incompatible", badSchema: true},
		{name: "empty storage path", noStorage: true},
		{name: "storage directory missing", badStorage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			if !tc.noWorker && !tc.noSchedule {
				ping := pool.ExpectPing()
				if tc.dbDown {
					ping.WillReturnError(errors.New("database unreachable"))
				} else {
					version := requiredSchemaVersion
					if tc.badSchema {
						version--
					}

					pool.ExpectQuery("select version from schema_info where").
						WillReturnRows(pgxmock.NewRows([]string{"version"}).AddRow(version))
				}
			}

			dir := t.TempDir()
			path := dir

			switch {
			case tc.noStorage:
				path = ""
			case tc.badStorage:
				path = filepath.Join(dir, "missing")
			}

			err = checkReadiness(
				t.Context(),
				pool,
				path,
				!tc.noWorker,
				!tc.noSchedule,
			)
			if tc.name == "dependencies ready" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}

			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Empty(t, entries)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestReadinessDuringLDAPFailure(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	pool.ExpectQuery("ListLDAPAccountsForSync").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"object_guid",
			"revision",
			"ad_checked_at",
			"mappings_revision",
		}).AddRow(
			pgtype.UUID{Bytes: uuid.New(), Valid: true},
			pgtype.UUID{Bytes: uuid.New(), Valid: true},
			int64(1), pgtype.Timestamptz{}, int64(1),
		))
	pool.ExpectPing()
	pool.ExpectQuery("select version from schema_info where").
		WillReturnRows(pgxmock.NewRows([]string{"version"}).AddRow(requiredSchemaVersion))

	syncer := auth.NewLDAPSync(
		pool,
		&ldaptest.Fake{LookupError: ldap.ErrUnavailable},
	)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		syncer.Run(ctx, slog.New(slog.DiscardHandler))
	}()

	t.Cleanup(func() {
		stop()
		<-done
	})

	require.Eventually(t, func() bool {
		_, code := syncer.SyncStatus()

		return code == "directory"
	}, 3*time.Second, 10*time.Millisecond)
	require.NoError(
		t,
		checkReadiness(t.Context(), pool, t.TempDir(), true, true),
	)
	require.NoError(t, pool.ExpectationsWereMet())
}
