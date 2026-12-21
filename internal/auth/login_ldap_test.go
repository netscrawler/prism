package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"prism/internal/auth/ldap"
	"prism/internal/auth/ldap/ldaptest"
	"prism/internal/metrics"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

// ldapDirectory готовит каталог с одной проверяемой учёткой.
func ldapDirectory(user ldap.User) *ldaptest.Fake {
	return &ldaptest.Fake{
		ByLogin:   map[string]ldap.User{user.Login: user},
		Passwords: map[string]string{user.Login: testPW},
	}
}

// expectLDAPGUIDLock фиксирует порядок захвата ревизии и LDAP-идентичности.
func expectLDAPGUIDLock(pool pgxmock.PgxPoolIface, guid uuid.UUID) {
	pool.ExpectQuery("from ldap_mappings_revision where singleton for share").
		WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(1)))
	pool.ExpectExec("select pg_advisory_xact_lock").
		WithArgs(pgtype.UUID{Bytes: guid, Valid: true}).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
}

// expectLDAPByGUID возвращает существующую учётку с тем же GUID.
func expectLDAPByGUID(
	pool pgxmock.PgxPoolIface,
	user ldap.User,
	id uuid.UUID,
	role string,
	checkedAt time.Duration,
) {
	expectLDAPGUIDLock(pool, user.GUID)
	pool.ExpectQuery("from accounts where source = 'ldap' and object_guid").
		WithArgs(pgtype.UUID{Bytes: user.GUID, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"login",
			"display_name",
			"email",
			"role",
			"permissions",
			"disabled",
			"object_guid",
			"dn",
			"ad_groups",
			"ad_checked_at",
			"telegram_linked",
		}).AddRow(
			pgtype.UUID{
				Bytes: id,
				Valid: true,
			}, "oldname", "Old Name", "old@example.com",
			role, []string{}, false, pgtype.UUID{Bytes: user.GUID, Valid: true},
			nil, []byte("[]"), ts(checkedAt), false,
		),
		)
}

// ldapMappingRows создаёт набор строк правил для заглушки SQL.
func ldapMappingRows() *pgxmock.Rows {
	return pgxmock.NewRows([]string{
		"id",
		"ad_group_guid",
		"ad_group_dn",
		"kind",
		"role",
		"access_group_id",
		"permission",
		"revision",
	})
}

// TestLDAPLoginCreatesAccountWithoutRole проверяет создание без выдачи сессии.
func TestLDAPLoginCreatesAccountWithoutRole(t *testing.T) {
	l, pool := newLogin(t)
	counter := metrics.LoginAttempts.WithLabelValues("ldap", "denied")
	before := testutil.ToFloat64(counter)
	user := ldap.User{
		GUID:        uuid.New(),
		Login:       "ivanov",
		DisplayName: "Ivan",
		Email:       "i@example.com",
		DN:          "cn=ivanov,dc=example,dc=com",
	}
	directory := ldapDirectory(user)
	l.SetDirectory(directory)

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).
		WithArgs("ivanov").
		WillReturnError(pgx.ErrNoRows)
	expectLDAPGUIDLock(pool, user.GUID)
	pool.ExpectQuery("from accounts where source = 'ldap' and object_guid").
		WithArgs(pgtype.UUID{Bytes: user.GUID, Valid: true}).
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_tombstones where object_guid").
		WithArgs(pgtype.UUID{Bytes: user.GUID, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
	pool.ExpectQuery(selectSQL).
		WithArgs("ivanov").
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows())
	pool.ExpectQuery("insert into accounts").WithArgs(
		pgxmock.AnyArg(), "ivanov", "Ivan", "i@example.com",
		pgtype.UUID{
			Bytes: user.GUID,
			Valid: true,
		}, &user.DN, []byte("[]"), ts(0), roleNone, []string{}, true,
	).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgtype.UUID{Bytes: uuid.New(), Valid: true}))
	pool.ExpectExec(auditSQL).WithArgs(
		pgxmock.AnyArg(), "ivanov", &testIP, "session", "auth.login",
		"account", "ivanov", "denied", reason("no_role"), "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), "ivanov", testPW, testIP)
	require.ErrorIs(t, err, ErrNoRole)
	require.InDelta(t, before+1, testutil.ToFloat64(counter), 0)
	require.Equal(t, []string{"authenticate:ivanov"}, directory.Calls)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestLDAPLoginRenameKeepsIdentityAndAssignsRights обновляет права и сохраняет ID.
func TestLDAPLoginRenameKeepsIdentityAndAssignsRights(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()
	adGroup := ldap.Group{GUID: uuid.New(), DN: "CN=Editors"}
	accessGroup := pgID(uuid.New())
	user := ldap.User{
		GUID:        uuid.New(),
		Login:       "newname",
		DisplayName: "New Name",
		Email:       "new@example.com",
		DN:          "cn=new,dc=example,dc=com",
		Groups:      []ldap.Group{adGroup},
	}
	directory := ldapDirectory(user)
	l.SetDirectory(directory)

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).
		WithArgs("newname").
		WillReturnError(pgx.ErrNoRows)
	expectLDAPByGUID(pool, user, id, roleNone, -time.Hour)
	pool.ExpectQuery(selectSQL).
		WithArgs("newname").
		WillReturnError(pgx.ErrNoRows)

	role, permission := RoleEditor, string(PermPublishReports)
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows().
			AddRow(pgID(uuid.New()), pgID(adGroup.GUID), adGroup.DN, "role", &role, nil, nil, int64(1)).
			AddRow(pgID(uuid.New()), pgID(adGroup.GUID), adGroup.DN, "permission", nil, nil, &permission, int64(1)).
			AddRow(pgID(uuid.New()), pgID(adGroup.GUID), adGroup.DN, "access_group", nil, accessGroup, nil, int64(1)),
		)
	pool.ExpectQuery("from account_groups ag").WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
	pool.ExpectExec("update accounts").
		WithArgs("newname", "New Name", "new@example.com", &user.DN, pgxmock.AnyArg(), ts(0),
			RoleEditor, []string{permission}, false, true, pgID(id)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectQuery("from access_groups where id").WithArgs(accessGroup).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "name_norm", "created_at", "revision", "description"}).
			AddRow(accessGroup, "Editors", "editors", ts(0), int64(1), ""))
	pool.ExpectExec("delete from account_groups").WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectExec("insert into account_groups").
		WithArgs(pgID(id), accessGroup).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	expectAudit(pool, id, "newname", "success", []byte("{}"))
	pool.ExpectCommit()

	got, err := l.Check(t.Context(), "newname", testPW, testIP)
	require.NoError(t, err)
	require.Equal(t, id, got.ID)
	require.Equal(t, "newname", got.Login)
	require.Equal(t, RoleEditor, got.Role)
	require.Equal(t, []string{permission}, got.Permissions)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestLDAPLoginWithoutRoleRevokesExistingCredentials(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()
	user := ldap.User{GUID: uuid.New(), Login: "ivanov"}
	l.SetDirectory(ldapDirectory(user))

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).WithArgs(user.Login).
		WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).AddRow(pgID(id), sourceLDAP, false))
	expectLDAPByGUID(pool, user, id, RoleAdmin, -time.Hour)
	acct{id: id, source: sourceLDAP}.expectSelect(pool, user.Login)
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows())
	pool.ExpectQuery("from account_groups ag").WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}).AddRow(pgID(uuid.New()), "Previous access"))
	pool.ExpectExec("update accounts").
		WithArgs(user.Login, "", "", &user.DN, []byte("[]"), ts(0), roleNone, []string{}, true, true, pgID(id)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec("delete from account_groups").WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec("update runs set state = 'cancelled'").WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, id, 2, 1, 0)
	pool.ExpectExec("update public_links set revoked_at").WithArgs(pgID(id)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectAudit(pool, id, user.Login, "denied", reason("no_role"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), user.Login, testPW, testIP)
	require.ErrorIs(t, err, ErrNoRole)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestLDAPLoginInvalidCredentialsDoesNotCheckMappedRole(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()
	user := ldap.User{GUID: uuid.New(), Login: "ivanov"}
	l.SetDirectory(ldapDirectory(user))

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).WithArgs(user.Login).
		WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).AddRow(pgID(id), sourceLDAP, false))
	expectAudit(pool, uuid.Nil, user.Login, "denied", reason("bad_password"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), user.Login, "wrong", testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestLDAPLoginLocalPriority запрещает обращение к AD для локальной учётки.
func TestLDAPLoginLocalPriority(t *testing.T) {
	l, pool := newLogin(t)
	counter := metrics.LoginAttempts.WithLabelValues("local", "success")
	before := testutil.ToFloat64(counter)
	directory := &ldaptest.Fake{AuthError: errors.New("must not call LDAP")}
	l.SetDirectory(directory)

	id := uuid.New()

	pool.ExpectBegin()
	pool.ExpectQuery("select id, source, disabled from accounts").
		WithArgs("ivanov").
		WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).
			AddRow(pgtype.UUID{Bytes: id, Valid: true}, "local", false))
	acct{id: id, source: "local"}.expectSelect(pool, "ivanov")
	pool.ExpectExec(okSQL).WithArgs(pgtype.UUID{Bytes: id, Valid: true}, ts(0)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectAudit(pool, id, "ivanov", "success", []byte("{}"))
	pool.ExpectCommit()

	got, err := l.Check(t.Context(), "ivanov", testPW, testIP)
	require.NoError(t, err)
	require.InDelta(t, before+1, testutil.ToFloat64(counter), 0)
	require.Equal(t, id, got.ID)
	require.Empty(t, directory.Calls)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestLDAPLoginCollision проверяет отказ без слияния двух идентичностей.
func TestLDAPLoginCollision(t *testing.T) {
	l, pool := newLogin(t)
	user := ldap.User{
		GUID:  uuid.New(),
		Login: "ivanov",
		DN:    "cn=ivanov,dc=example,dc=com",
	}
	directory := &ldaptest.Fake{
		ByLogin:   map[string]ldap.User{"alias": user},
		Passwords: map[string]string{"alias": testPW},
	}
	l.SetDirectory(directory)

	localID := uuid.New()

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).WithArgs("alias").WillReturnError(pgx.ErrNoRows)
	expectLDAPGUIDLock(pool, user.GUID)
	pool.ExpectQuery("from accounts where source = 'ldap' and object_guid").
		WithArgs(pgtype.UUID{Bytes: user.GUID, Valid: true}).
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_tombstones where object_guid").
		WithArgs(pgtype.UUID{Bytes: user.GUID, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
	acct{id: localID, source: "local"}.expectSelect(pool, "ivanov")
	expectAudit(pool, uuid.Nil, "alias", "denied", reason("login_collision"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), "alias", testPW, testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.NoError(t, pool.ExpectationsWereMet())
}

// delayedLDAPBind продвигает часы теста во время ответа каталога.
type delayedLDAPBind struct {
	ldap.Directory

	afterBind func()
}

func (d delayedLDAPBind) Authenticate(
	login, password string,
) (ldap.User, error) {
	user, err := d.Directory.Authenticate(login, password)
	d.afterBind()

	return user, err
}

func TestLDAPLoginRejectsBindOlderThanStoredADCheck(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()
	user := ldap.User{GUID: uuid.New(), Login: "ivanov"}
	now := testNow

	l.now = func() time.Time { return now }
	l.SetDirectory(delayedLDAPBind{
		Directory: ldapDirectory(user),
		afterBind: func() { now = now.Add(2 * time.Second) },
	})

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).WithArgs(user.Login).
		WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).AddRow(pgID(id), sourceLDAP, false))
	expectLDAPByGUID(pool, user, id, roleNone, time.Second)
	expectAudit(pool, id, user.Login, "denied", reason("stale_ldap_bind"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), user.Login, testPW, testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestLDAPLoginUnavailable сохраняет БД без изменений при отказе AD.
func TestLDAPLoginUnavailable(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"connection", ldap.ErrUnavailable},
		{
			"incomplete directory data",
			fmt.Errorf("directory details: %w", ldap.ErrDirectory),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, pool := newLogin(t)
			l.SetDirectory(&ldaptest.Fake{AuthError: tt.err})
			pool.ExpectBegin()
			pool.ExpectQuery(selectSQL).
				WithArgs("ivanov").
				WillReturnError(pgx.ErrNoRows)
			pool.ExpectRollback()

			_, err := l.Check(t.Context(), "ivanov", testPW, testIP)
			require.Equal(t, ErrLDAPUnavailable, err)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

// TestLDAPLoginWrongLocalPasswordDoesNotFallback запрещает обход локального пароля.
func TestLDAPLoginWrongLocalPasswordDoesNotFallback(t *testing.T) {
	l, pool := newLogin(t)
	directory := &ldaptest.Fake{ByLogin: map[string]ldap.User{
		"ivanov": {GUID: uuid.New(), Login: "ivanov"},
	}, Passwords: map[string]string{"ivanov": "wrong"}}
	l.SetDirectory(directory)

	id := uuid.New()

	pool.ExpectBegin()
	pool.ExpectQuery("select id, source, disabled from accounts").
		WithArgs("ivanov").
		WillReturnRows(pgxmock.NewRows([]string{"id", "source", "disabled"}).
			AddRow(pgtype.UUID{Bytes: id, Valid: true}, "local", false))
	acct{id: id, source: "local"}.expectSelect(pool, "ivanov")
	pool.ExpectExec(failSQL).WithArgs(
		pgtype.UUID{Bytes: id, Valid: true}, int32(1), pgtype.Timestamptz{},
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectAudit(pool, id, "ivanov", "denied", reason("bad_password"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), "ivanov", "wrong", testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.Empty(t, directory.Calls)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestLDAPTombstoneBlocksUntilAdminRemovesIt проверяет явное восстановление доступа.
func TestLDAPTombstoneBlocksUntilAdminRemovesIt(t *testing.T) {
	l, pool := newLogin(t)
	user := ldap.User{
		GUID:  uuid.New(),
		Login: "ivanov",
		DN:    "cn=ivanov,dc=example,dc=com",
	}
	directory := ldapDirectory(user)
	l.SetDirectory(directory)

	admin := NewAdmin(pool)
	tombstoneID := uuid.New()
	guid := pgtype.UUID{Bytes: user.GUID, Valid: true}

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).
		WithArgs("ivanov").
		WillReturnError(pgx.ErrNoRows)
	expectLDAPGUIDLock(pool, user.GUID)
	pool.ExpectQuery("from accounts where source = 'ldap' and object_guid").
		WithArgs(guid).WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_tombstones where object_guid").
		WithArgs(guid).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
	expectAudit(pool, uuid.Nil, "ivanov", "denied", reason("tombstone"))
	pool.ExpectCommit()

	_, err := l.Check(t.Context(), "ivanov", testPW, testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)

	pool.ExpectBegin()
	pool.ExpectExec("delete from ldap_tombstones where id").
		WithArgs(pgtype.UUID{Bytes: tombstoneID, Valid: true}).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		"ldap_tombstone.delete", "ldap_tombstone", tombstoneID.String(),
		"success", []byte("{}"), "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()
	require.NoError(t, admin.DeleteLDAPTombstone(adminCtx(), tombstoneID))

	pool.ExpectBegin()
	pool.ExpectQuery(selectSQL).
		WithArgs("ivanov").
		WillReturnError(pgx.ErrNoRows)
	expectLDAPGUIDLock(pool, user.GUID)
	pool.ExpectQuery("from accounts where source = 'ldap' and object_guid").
		WithArgs(guid).WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_tombstones where object_guid").
		WithArgs(guid).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
	pool.ExpectQuery(selectSQL).
		WithArgs("ivanov").
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows())
	pool.ExpectQuery("insert into accounts").WithArgs(
		pgxmock.AnyArg(),
		"ivanov", "", "", guid, &user.DN, []byte("[]"), pgxmock.AnyArg(),
		roleNone, []string{}, true,
	).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).
			AddRow(pgtype.UUID{Bytes: uuid.New(), Valid: true}))
	pool.ExpectExec(auditSQL).WithArgs(
		pgxmock.AnyArg(), "ivanov", &testIP, "session", "auth.login",
		"account", "ivanov", "denied", reason("no_role"), "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	_, err = l.Check(t.Context(), "ivanov", testPW, testIP)
	require.ErrorIs(t, err, ErrNoRole)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestAdminDeleteLDAPAccountCreatesTombstoneInTransaction проверяет атомарность удаления.
func TestAdminDeleteLDAPAccountCreatesTombstoneInTransaction(t *testing.T) {
	admin, pool := newAdmin(t)
	guid := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "ivanov", "ldap", "none", []string{}),
	)
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectQuery("select object_guid, login from accounts").
		WithArgs(pgID(pwTarget)).
		WillReturnRows(pgxmock.NewRows([]string{"object_guid", "login"}).AddRow(guid, "ivanov"))
	pool.ExpectExec("insert into ldap_tombstones").WithArgs(
		pgxmock.AnyArg(), guid, "ivanov", pgID(pwAdmin),
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec("update runs set state").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec(delAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.delete", "account",
		"ivanov", "success",
		details{
			"login":        "ivanov",
			"source":       "ldap",
			"role":         "none",
			"public_links": 0,
		},
		"",
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()
	require.NoError(t, admin.Delete(adminCtx(), pwAdmin, pwTarget))
	require.NoError(t, pool.ExpectationsWereMet())
}
