package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"support_bot/internal/auth/ldap"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Значения ниже обозначают LDAP-источник учётной записи и отсутствие назначенной роли.
const (
	// sourceLDAP обозначает учётную запись из LDAP-каталога.
	sourceLDAP = "ldap"
	// roleNone — роль учётной записи без назначенного доступа.
	roleNone = "none"
	// reasonDisabled — причина отказа для отключённой учётной записи.
	reasonDisabled = "disabled"
)

// validLDAPLogin применяет лимит AD-логина в Unicode-символах.
func validLDAPLogin(login string) bool {
	n := utf8.RuneCountInString(login)

	return n > 0 && n <= 256
}

// attemptLDAPOrLocal сохраняет приоритет local и привязывает AD-вход к GUID.
func (l *Login) attemptLDAPOrLocal(
	ctx context.Context, q *sqlcgen.Queries, login, password string,
	source *string,
) (Account, string, error) {
	if !validLDAPLogin(login) {
		CheckDummy(password)

		return Account{}, "unknown_login", nil
	}

	// Не держим блокировку строки во время сетевого LDAP-запроса.
	row, err := q.GetAccountByLogin(ctx, login)
	switch {
	case err == nil && row.Source == sourceLocal:
		*source = sourceLocal

		return l.attemptLocal(ctx, q, login, password)

	case err == nil && row.Disabled:
		return Account{ID: row.ID.Bytes}, reasonDisabled, nil
	case err == nil, errors.Is(err, pgx.ErrNoRows):
	default:
		return Account{}, "", fmt.Errorf("get account: %w", err)
	}

	if password == "" {
		return Account{}, "empty_password", nil
	}

	bindStarted := l.now()
	user, err := l.directory.Authenticate(login, password)

	if errors.Is(err, ldap.ErrInvalidCredentials) {
		return Account{}, "bad_password", nil
	}

	if errors.Is(err, ldap.ErrUnavailable) ||
		errors.Is(err, ldap.ErrDirectory) {
		return Account{}, "", ErrLDAPUnavailable
	}

	if err != nil {
		return Account{}, "", fmt.Errorf("authenticate LDAP: %w", err)
	}

	user.Login = NormalizeLogin(user.Login)
	if !validLDAPLogin(user.Login) || user.GUID == uuid.Nil {
		return Account{}, "", errors.New("LDAP returned invalid identity")
	}

	// Общая блокировка удерживает правила до коммита и предшествует блокировкам учёток.
	if _, lockErr := q.LockLDAPMappingsRevisionForShare(ctx); lockErr != nil {
		return Account{}, "", fmt.Errorf(
			"lock LDAP mappings revision: %w",
			lockErr,
		)
	}

	guid := pgtype.UUID{Bytes: user.GUID, Valid: true}
	// The transaction lock closes the gap between lookup and first insert.
	if lockErr := q.LockLDAPGUID(ctx, guid); lockErr != nil {
		return Account{}, "", fmt.Errorf("lock LDAP identity: %w", lockErr)
	}

	existing, err := q.GetLDAPAccountByGUIDForUpdate(ctx, guid)
	newAccount := errors.Is(err, pgx.ErrNoRows)

	if err != nil && !newAccount {
		return Account{}, "", fmt.Errorf("get LDAP account: %w", err)
	}

	// Удалённый GUID нельзя автоматически создать снова.
	switch {
	case newAccount:
		tombstone, tombstoneErr := q.HasLDAPTombstone(ctx, guid)
		if tombstoneErr != nil {
			return Account{}, "", fmt.Errorf(
				"check LDAP tombstone: %w",
				tombstoneErr,
			)
		}

		if tombstone {
			return Account{}, "tombstone", nil
		}

	case existing.Disabled:
		return Account{ID: existing.ID.Bytes}, reasonDisabled, nil
	case existing.AdCheckedAt.Valid && existing.AdCheckedAt.Time.After(bindStarted):
		// Более свежая проверка могла отозвать доступ после начала bind.
		return Account{ID: existing.ID.Bytes}, "stale_ldap_bind", nil
	}

	// Сверяем возвращённый AD-логин с занятыми локальными и LDAP-именами.
	collision, err := q.GetAccountByLoginForUpdate(ctx, user.Login)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Account{}, "", fmt.Errorf("check LDAP login collision: %w", err)
	}

	if err == nil && (newAccount || collision.ID != existing.ID) {
		return Account{}, "login_collision", nil
	}

	return l.finishLDAPLogin(ctx, q, user, existing)
}

// finishLDAPLogin обновляет LDAP-профиль и права и отзывает доступ после потери роли.
func (l *Login) finishLDAPLogin(
	ctx context.Context, q *sqlcgen.Queries, user ldap.User,
	existing sqlcgen.GetLDAPAccountByGUIDForUpdateRow,
) (Account, string, error) {
	mappings, err := loadLDAPMappings(ctx, q)
	if err != nil {
		return Account{}, "", err
	}

	rights := ldap.Compute(user.Groups, mappings)
	role := ldapRole(rights)

	permissions := nonEmpty(rights.Permissions)

	groups := user.Groups
	if groups == nil {
		groups = []ldap.Group{}
	}

	groupJSON, err := json.Marshal(groups)
	if err != nil {
		return Account{}, "", fmt.Errorf("marshal AD groups: %w", err)
	}

	now := pgtype.Timestamptz{Time: l.now(), Valid: true}
	id := existing.ID
	newAccount := !id.Valid
	groupsChanged := len(rights.Groups) != 0

	if !newAccount {
		currentGroups, listErr := q.ListAccountGroups(ctx, id)
		if listErr != nil {
			return Account{}, "", fmt.Errorf(
				"list LDAP account groups: %w",
				listErr,
			)
		}

		groupsChanged = !sameGroupSets(rights.Groups, currentGroups)
	}

	if newAccount {
		id = pgtype.UUID{Bytes: uuid.New(), Valid: true}

		_, err = q.CreateLDAPAccount(ctx, sqlcgen.CreateLDAPAccountParams{
			ID:          id,
			Login:       user.Login,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			ObjectGuid:  pgtype.UUID{Bytes: user.GUID, Valid: true},
			Dn:          &user.DN,
			AdGroups:    groupJSON,
			AdCheckedAt: now,
			Role:        role,
			Permissions: permissions,
			AdDenied:    !rights.HasRole,
		})
		if err != nil {
			return Account{}, "", fmt.Errorf("create LDAP account: %w", err)
		}
	} else if err := q.UpdateLDAPAccount(ctx, sqlcgen.UpdateLDAPAccountParams{
		ID:            id,
		Login:         user.Login,
		DisplayName:   user.DisplayName,
		Email:         user.Email,
		Dn:            &user.DN,
		AdGroups:      groupJSON,
		AdCheckedAt:   now,
		Role:          role,
		Permissions:   permissions,
		AdDenied:      !rights.HasRole,
		GroupsChanged: groupsChanged,
	}); err != nil {
		return Account{}, "", fmt.Errorf("update LDAP account: %w", err)
	}

	if groupsChanged {
		if err := replaceGroups(ctx, q, id, rights.Groups); err != nil {
			return Account{}, "", err
		}
	}

	acc := Account{
		ID:             id.Bytes,
		Login:          user.Login,
		DisplayName:    user.DisplayName,
		Email:          user.Email,
		Source:         sourceLDAP,
		Role:           role,
		Permissions:    permissions,
		TelegramLinked: existing.TelegramLinked,
	}
	if !rights.HasRole && !newAccount {
		if _, _, _, err := l.revoker.RevokeAccountCredentials(
			ctx,
			q,
			acc.ID,
		); err != nil {
			return Account{}, "", fmt.Errorf("revoke LDAP credentials: %w", err)
		}
	}

	if !newAccount &&
		lostPublishReports(
			existing.Role,
			existing.Permissions,
			role,
			permissions,
		) {
		if _, err := l.revoker.RevokePublicLinks(ctx, q, acc.ID); err != nil {
			return Account{}, "", fmt.Errorf(
				"revoke LDAP public links: %w",
				err,
			)
		}
	}

	if !rights.HasRole {
		return acc, reasonNoRole, nil
	}

	return acc, "", nil
}
