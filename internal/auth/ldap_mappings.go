package auth

import (
	"context"
	"encoding/json"
	"fmt"

	"support_bot/internal/auth/ldap"
	"support_bot/internal/db/sqlcgen"
)

// loadLDAPMappings читает правила для вычисления LDAP-прав.
func loadLDAPMappings(
	ctx context.Context,
	q *sqlcgen.Queries,
) ([]ldap.Mapping, error) {
	rows, err := q.ListLDAPMappings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list LDAP mappings: %w", err)
	}

	mappings := make([]ldap.Mapping, 0, len(rows))
	for _, row := range rows {
		mapping := ldap.Mapping{
			ADGroupGUID: row.AdGroupGuid.Bytes, Kind: row.Kind,
			AccessGroupID: row.AccessGroupID.Bytes,
		}
		if row.Role != nil {
			mapping.Role = *row.Role
		}

		if row.Permission != nil {
			mapping.Permission = *row.Permission
		}

		mappings = append(mappings, mapping)
	}

	return mappings, nil
}

// ldapRole преобразует отсутствие сопоставленной роли в состояние учётки.
func ldapRole(rights ldap.Rights) string {
	if !rights.HasRole {
		return roleNone
	}

	return rights.Role
}

// recalculateLDAPAccounts применяет правила к сохранённым группам AD, не продлевая их достоверность.
func (a *Admin) recalculateLDAPAccounts(
	ctx context.Context,
	q *sqlcgen.Queries,
) error {
	mappings, err := loadLDAPMappings(ctx, q)
	if err != nil {
		return err
	}

	accounts, err := q.ListLDAPAccountsForMappingUpdate(ctx)
	if err != nil {
		return fmt.Errorf("lock LDAP accounts: %w", err)
	}

	for _, account := range accounts {
		var groups []ldap.Group

		if len(account.AdGroups) != 0 {
			if err := json.Unmarshal(account.AdGroups, &groups); err != nil {
				return fmt.Errorf("decode cached AD groups: %w", err)
			}
		}

		if err := a.updateLDAPAccountMapping(
			ctx,
			q,
			account,
			ldap.Compute(groups, mappings),
		); err != nil {
			return err
		}
	}

	return nil
}

// updateLDAPAccountMapping сохраняет изменения прав под блокировкой учётки.
func (a *Admin) updateLDAPAccountMapping(
	ctx context.Context,
	q *sqlcgen.Queries,
	account sqlcgen.ListLDAPAccountsForMappingUpdateRow,
	rights ldap.Rights,
) error {
	groups, err := q.ListAccountGroups(ctx, account.ID)
	if err != nil {
		return fmt.Errorf("list LDAP account groups: %w", err)
	}

	role := ldapRole(rights)
	denied := account.AdDenied || !rights.HasRole
	groupsChanged := !sameGroupSets(rights.Groups, groups)

	if !groupsChanged && role == account.Role && denied == account.AdDenied &&
		sameStrings(rights.Permissions, account.Permissions) {
		return nil
	}

	if err := q.UpdateLDAPAccountRights(
		ctx,
		sqlcgen.UpdateLDAPAccountRightsParams{
			ID:          account.ID,
			Role:        role,
			Permissions: nonEmpty(rights.Permissions),
			AdDenied:    denied,
		},
	); err != nil {
		return fmt.Errorf("update LDAP account rights: %w", err)
	}

	if groupsChanged {
		if err := replaceGroups(ctx, q, account.ID, rights.Groups); err != nil {
			return err
		}
	}

	if !rights.HasRole && (!account.AdDenied || account.Role != roleNone) {
		if _, _, _, err := a.revoker.RevokeAccountCredentials(
			ctx,
			q,
			account.ID.Bytes,
		); err != nil {
			return fmt.Errorf("revoke LDAP credentials: %w", err)
		}
	}

	return nil
}
