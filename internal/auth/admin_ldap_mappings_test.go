package auth

import (
	"encoding/json"
	"testing"

	"support_bot/internal/auth/ldap"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

// expectBumpLDAPMappingsRevision ожидает глобальную блокировку перед изменением правил.
func expectBumpLDAPMappingsRevision(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery("update ldap_mappings_revision").
		WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(2)))
}

func TestDeleteLDAPMappingRevokesRoleInSameTransaction(t *testing.T) {
	a, pool := newAdmin(t)
	mappingID, accountID := uuid.New(), uuid.New()
	adGroup := ldap.Group{GUID: uuid.New(), DN: "CN=Editors"}
	groups, err := json.Marshal([]ldap.Group{adGroup})
	require.NoError(t, err)

	role := RoleEditor

	pool.ExpectBegin()
	expectBumpLDAPMappingsRevision(pool)
	pool.ExpectQuery("from ldap_mappings where id").WithArgs(pgID(mappingID)).
		WillReturnRows(ldapMappingRows().AddRow(pgID(mappingID), pgID(adGroup.GUID), adGroup.DN,
			"role", &role, nil, nil, int64(1)))
	pool.ExpectExec("delete from ldap_mappings where id").
		WithArgs(pgID(mappingID), int64(1)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows())
	pool.ExpectQuery("from accounts where source = 'ldap' order by id for update").
		WillReturnRows(pgxmock.NewRows([]string{"id", "role", "permissions", "ad_groups", "ad_denied"}).
			AddRow(pgID(accountID), RoleEditor, []string{string(PermPublishReports)}, groups, false),
		)
	pool.ExpectQuery("from account_groups ag").WithArgs(pgID(accountID)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
	pool.ExpectExec("set role = \\$2, permissions = \\$3, ad_denied = \\$4, revision = revision \\+ 1").
		WithArgs(pgID(accountID), roleNone, []string{}, true).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec(delSessSQL).
		WithArgs(pgID(accountID)).
		WillReturnResult(pgxmock.NewResult("DELETE", 2))
	pool.ExpectExec(revokeAllSQL).
		WithArgs(pgID(accountID), ts(0)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec(auditSQL).
		WithArgs(pgID(pwAdmin), "admin", &testIP, "session", "ldap_mapping.delete",
			"ldap_mapping", mappingID.String(), "success", pgxmock.AnyArg(), "").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	require.NoError(t, a.DeleteLDAPMapping(adminCtx(), mappingID, 1))
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestUpdateLDAPMappingStaleRevisionPrecedesInvalidTarget(t *testing.T) {
	a, pool := newAdmin(t)
	id := uuid.New()
	role := RoleViewer
	pool.ExpectQuery("from ldap_mappings where id").WithArgs(pgID(id)).
		WillReturnRows(ldapMappingRows().AddRow(pgID(id), pgID(uuid.New()), "CN=Viewers",
			"role", &role, nil, nil, int64(2)))

	_, err := a.UpdateLDAPMapping(t.Context(), id, 1, LDAPMappingInput{})

	var conflict *store.VersionConflictError

	require.ErrorAs(t, err, &conflict)
	require.Equal(t, int64(2), conflict.Current)
	require.NoError(t, pool.ExpectationsWereMet())
}

// previewLDAPDirectory возвращает профиль существующего в AD пользователя без пароля.
type previewLDAPDirectory struct {
	ldap.MappingDirectory

	user ldap.User
}

func (d previewLDAPDirectory) LookupLogin(login string) (ldap.User, error) {
	if login == d.user.Login {
		return d.user, nil
	}

	return ldap.User{}, ldap.ErrNotFound
}

func TestPreviewLDAPMappingAuditsWithoutUpdatingAccounts(t *testing.T) {
	a, pool := newAdmin(t)
	group := ldap.Group{GUID: uuid.New(), DN: "CN=Editors"}
	a.SetLDAPMappingDirectory(previewLDAPDirectory{user: ldap.User{
		GUID: uuid.New(), Login: "editor", Groups: []ldap.Group{group},
	}})

	role := RoleEditor
	perm := string(PermPublishReports)
	accessGroup := uuid.New()
	pool.ExpectQuery("from ldap_mappings order by id").
		WillReturnRows(ldapMappingRows().
			AddRow(pgID(uuid.New()), pgID(group.GUID), group.DN, "role", &role, nil, nil, int64(1)).
			AddRow(pgID(uuid.New()), pgID(group.GUID), group.DN, "access_group", nil, pgID(accessGroup), nil, int64(1)).
			AddRow(pgID(uuid.New()), pgID(group.GUID), group.DN, "permission", nil, nil, &perm, int64(1)),
		)
	pool.ExpectExec(auditSQL).
		WithArgs(pgID(pwAdmin), "admin", &testIP, "session", "ldap_mapping.preview",
			"ldap_mapping", "", "success", []byte("{}"), "").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	got, err := a.PreviewLDAPMapping(adminCtx(), " Editor ")
	require.NoError(t, err)
	require.Equal(t, LDAPMappingPreview{
		ADGroups: []ldap.Group{
			group,
		},
		Role:        role,
		Groups:      []uuid.UUID{accessGroup},
		Permissions: []string{perm},
	}, got)
	require.NoError(t, pool.ExpectationsWereMet())
}
