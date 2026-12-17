package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"testing"
	"time"

	"support_bot/internal/auth/ldap"
	"support_bot/internal/auth/ldap/ldaptest"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
)

func TestPostgresLDAPSyncCancelsQueuedRunsWithoutCredentials(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	accountID, objectGUID, runID := uuid.New(), uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `
		insert into accounts (id, object_guid, login, source, role)
		values ($1, $2, 'editor', 'ldap', 'editor')
	`, accountID, objectGUID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into runs (id, kind, state, author_id)
		values ($1, 'telegram', 'queued', $2)
	`, runID, accountID)
	require.NoError(t, err)

	sync := NewLDAPSync(
		pool,
		ldapDirectory(
			ldap.User{GUID: objectGUID, Login: "editor", Disabled: true},
		),
	)
	sync.runOnce(ctx, slog.New(slog.DiscardHandler))

	var state, code string

	require.NoError(
		t,
		pool.QueryRow(ctx, "select state, coalesce(error_code, '') from runs where id=$1", runID).
			Scan(&state, &code),
	)
	require.Equal(t, "cancelled", state)
	require.Equal(t, "account_disabled", code)
}

func TestLDAPSyncMetrics(t *testing.T) {
	_, pool := newSessions(t)
	candidate := sqlcgen.ListLDAPAccountsForSyncRow{
		ID: pgID(uuid.New()), ObjectGuid: pgID(uuid.New()), MappingsRevision: 1,
		Revision: 1, AdCheckedAt: ts(-time.Hour),
	}
	user := ldap.User{
		GUID:     candidate.ObjectGuid.Bytes,
		Login:    "editor",
		Disabled: true,
	}
	directory := ldapDirectory(user)
	s := NewLDAPSync(pool, directory)
	now := time.Now().Add(-time.Hour)

	s.now = func() time.Time { return now }

	log := slog.New(slog.DiscardHandler)
	rows := func() *pgxmock.Rows {
		return pgxmock.NewRows(
			[]string{
				"id",
				"object_guid",
				"revision",
				"ad_checked_at",
				"mappings_revision",
			},
		)
	}
	list := "cross join ldap_mappings_revision"

	previousAge, previousDirectoryErrors, previousDatabaseErrors := ldapSyncMetrics(
		t,
	)

	pool.ExpectQuery(list).
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnError(errors.New("query failed"))
	s.runOnce(t.Context(), log)

	lastSuccess, statusCode := s.SyncStatus()
	require.True(t, lastSuccess.IsZero())
	require.Equal(t, "database", statusCode)

	pool.ExpectQuery(list).
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnError(context.Canceled)
	s.runOnce(t.Context(), log)

	directory.LookupError = ldap.ErrUnavailable

	pool.ExpectQuery(list).
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows().AddRow(candidate.ID, candidate.ObjectGuid, candidate.Revision,
			candidate.AdCheckedAt, candidate.MappingsRevision))
	s.runOnce(t.Context(), log)

	lastSuccess, statusCode = s.SyncStatus()
	require.True(t, lastSuccess.IsZero())
	require.Equal(t, "directory", statusCode)

	age, directoryErrors, databaseErrors := ldapSyncMetrics(t)
	require.InDelta(t, previousDirectoryErrors+1, directoryErrors, 0)
	require.InDelta(t, previousDatabaseErrors+1, databaseErrors, 0)

	if math.IsNaN(previousAge) {
		require.True(t, math.IsNaN(age))
	} else {
		require.GreaterOrEqual(t, age, previousAge)
	}

	directory.LookupError = nil

	pool.ExpectQuery(list).
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows().AddRow(candidate.ID, candidate.ObjectGuid, candidate.Revision,
			candidate.AdCheckedAt, candidate.MappingsRevision))
	expectSyncRevisions(pool, candidate, user.Login, roleNone, true)
	pool.ExpectQuery("from account_groups ag").WithArgs(candidate.ID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
	pool.ExpectExec("set ad_groups").
		WithArgs([]byte("[]"), pgxmock.AnyArg(), roleNone, []string{}, true,
			(*string)(
				nil,
			), &user.DisplayName, &user.Email, &user.DN, false, candidate.ID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectCommit()
	s.runOnce(t.Context(), log)

	lastSuccess, statusCode = s.SyncStatus()
	require.Equal(t, now, lastSuccess)
	require.Empty(t, statusCode)

	oldAge, _, _ := ldapSyncMetrics(t)
	require.GreaterOrEqual(t, oldAge, time.Hour.Seconds())

	now = time.Now()

	pool.ExpectQuery(list).
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows())
	s.runOnce(t.Context(), log)

	age, directoryErrors, databaseErrors = ldapSyncMetrics(t)
	require.GreaterOrEqual(t, age, oldAge)
	require.InDelta(t, previousDirectoryErrors+1, directoryErrors, 0)
	require.InDelta(t, previousDatabaseErrors+1, databaseErrors, 0)
	require.NoError(t, pool.ExpectationsWereMet())
}

// ldapSyncMetrics проверяет число ошибок и возвращает возраст последнего цикла.
func ldapSyncMetrics(
	t *testing.T,
) (age, directoryErrors, databaseErrors float64) {
	t.Helper()

	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)

	var foundAge bool

	categories := make(map[string]float64, 2)

	for _, family := range families {
		switch family.GetName() {
		case "sbot_ldap_sync_last_success_age_seconds":
			require.Len(t, family.GetMetric(), 1)

			age = family.GetMetric()[0].GetGauge().GetValue()
			foundAge = true

		case "sbot_ldap_sync_errors_total":
			for _, metric := range family.GetMetric() {
				require.Len(t, metric.GetLabel(), 1)

				label := metric.GetLabel()[0]
				require.Equal(t, "category", label.GetName())

				categories[label.GetValue()] = metric.GetCounter().GetValue()
			}
		}
	}

	require.True(t, foundAge)
	require.Len(t, categories, 2)
	require.Contains(t, categories, "directory")
	require.Contains(t, categories, "database")

	return age, categories["directory"], categories["database"]
}

// expectSyncRevisions фиксирует порядок блокировок и исходный снимок учётки.
func expectSyncRevisions(
	pool pgxmock.PgxPoolIface,
	candidate sqlcgen.ListLDAPAccountsForSyncRow,
	login string,
	role string,
	denied bool,
) {
	pool.ExpectBegin()
	pool.ExpectQuery("from ldap_mappings_revision where singleton for share").
		WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(candidate.MappingsRevision))
	pool.ExpectQuery("source = 'ldap' for update").WithArgs(candidate.ID).
		WillReturnRows(pgxmock.NewRows([]string{"revision", "ad_checked_at", "role", "permissions", "ad_denied", "login"}).
			AddRow(candidate.Revision, candidate.AdCheckedAt, role, []string{}, denied, login),
		)
}

func TestLDAPSyncIgnoresUnusableResults(t *testing.T) {
	candidate := sqlcgen.ListLDAPAccountsForSyncRow{
		ID: pgID(uuid.New()), ObjectGuid: pgID(uuid.New()), MappingsRevision: 1,
	}
	user := ldap.User{GUID: candidate.ObjectGuid.Bytes, Login: "editor"}
	t.Run("directory failure performs no writes", func(t *testing.T) {
		_, pool := newSessions(t)
		directory := ldapDirectory(user)

		directory.LookupError = ldap.ErrUnavailable

		s := NewLDAPSync(pool, directory)

		s.now = func() time.Time { return testNow }

		require.ErrorIs(
			t,
			s.syncAccount(t.Context(), candidate),
			ErrLDAPUnavailable,
		)
		require.Equal(
			t,
			[]string{"lookup:" + user.GUID.String()},
			directory.Calls,
		)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run(
		"mapping revision changed during directory lookup",
		func(t *testing.T) {
			_, pool := newSessions(t)
			s := NewLDAPSync(pool, ldapDirectory(user))

			s.now = func() time.Time { return testNow }

			pool.ExpectBegin()
			pool.ExpectQuery("from ldap_mappings_revision where singleton for share").
				WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(candidate.MappingsRevision + 1))
			pool.ExpectCommit()

			require.NoError(t, s.syncAccount(t.Context(), candidate))
			require.NoError(t, pool.ExpectationsWereMet())
		},
	)
}

func TestLDAPSyncDenialAndRecovery(t *testing.T) {
	candidate := sqlcgen.ListLDAPAccountsForSyncRow{
		ID: pgID(uuid.New()), ObjectGuid: pgID(uuid.New()), MappingsRevision: 1,
		Revision: 1, AdCheckedAt: ts(-time.Hour),
	}
	group := ldap.Group{GUID: uuid.New(), DN: "CN=Editors"}
	groups, err := json.Marshal([]ldap.Group{group})
	require.NoError(t, err)

	t.Run(
		"AD disabled revokes credentials even with a login collision",
		func(t *testing.T) {
			_, pool := newSessions(t)
			user := ldap.User{
				GUID:     candidate.ObjectGuid.Bytes,
				Login:    "editor",
				Disabled: true,
			}
			s := NewLDAPSync(pool, ldapDirectory(user))

			s.now = func() time.Time { return testNow }

			expectSyncRevisions(pool, candidate, "old-login", RoleEditor, false)
			pool.ExpectQuery("from account_groups ag").WithArgs(candidate.ID).
				WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
			pool.ExpectQuery(selectSQL).WithArgs(user.Login).
				WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).AddRow(pgID(uuid.New()), sourceLocal, false))
			pool.ExpectExec("set ad_groups").
				WithArgs([]byte("[]"), ts(0), roleNone, []string{}, true,
					(*string)(
						nil,
					), &user.DisplayName, &user.Email, &user.DN, false, candidate.ID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectExec("update runs set state = 'cancelled'").
				WithArgs(candidate.ID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			expectRevokeAll(pool, uuid.UUID(candidate.ID.Bytes), 2, 1, 0)
			pool.ExpectExec("update public_links set revoked_at").
				WithArgs(candidate.ID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 0))
			pool.ExpectExec(auditSQL).
				WithArgs(pgxmock.AnyArg(), "", pgxmock.AnyArg(), "system",
					"ldap.sync.revoke", "account", uuid.UUID(candidate.ID.Bytes).String(), "success",
					details{
						"reason":       "disabled",
						"sessions":     2,
						"api_tokens":   1,
						"link_codes":   0,
						"public_links": 0,
					}, "").
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			pool.ExpectCommit()

			require.NoError(t, s.syncAccount(t.Context(), candidate))
			require.NoError(t, pool.ExpectationsWereMet())
		},
	)

	t.Run(
		"background recovery updates renamed profile and leaves AD denial set",
		func(t *testing.T) {
			_, pool := newSessions(t)
			user := ldap.User{
				GUID:        candidate.ObjectGuid.Bytes,
				Login:       "editor",
				DisplayName: "New Name",
				Email:       "new@example.com",
				DN:          "CN=Renamed",
				Groups:      []ldap.Group{group},
			}
			directory := &ldaptest.Fake{ByLogin: map[string]ldap.User{
				user.Login: user,
			}}
			s := NewLDAPSync(pool, directory)

			s.now = func() time.Time { return testNow }

			expectSyncRevisions(pool, candidate, "old-login", roleNone, true)

			role := RoleEditor
			pool.ExpectQuery("from ldap_mappings order by id").
				WillReturnRows(ldapMappingRows().
					AddRow(pgID(uuid.New()), pgID(group.GUID), group.DN, keyRole, &role, nil, nil, int64(1)),
				)
			pool.ExpectQuery("from account_groups ag").WithArgs(candidate.ID).
				WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
			pool.ExpectQuery(selectSQL).
				WithArgs(user.Login).
				WillReturnError(pgx.ErrNoRows)
			pool.ExpectExec("set ad_groups").
				WithArgs(groups, ts(0), RoleEditor, []string{}, true,
					&user.Login, &user.DisplayName, &user.Email, &user.DN, false, candidate.ID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectCommit()

			require.NoError(t, s.syncAccount(t.Context(), candidate))
			require.NoError(t, pool.ExpectationsWereMet())
		},
	)
}
