package auth

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// LDAPMappingInput задаёт цель сопоставления группы AD.
type LDAPMappingInput struct {
	// ADGroupGUID — неизменяемый идентификатор группы AD.
	ADGroupGUID uuid.UUID `json:"ad_group_guid"`
	// Kind — тип назначения.
	Kind string `json:"kind"`
	// Role — назначаемая роль.
	Role *string `json:"role,omitempty"`
	// AccessGroupID — назначаемая группа доступа.
	AccessGroupID *uuid.UUID `json:"access_group_id,omitempty"`
	// Permission — назначаемое полномочие.
	Permission *string `json:"permission,omitempty"`
}

// LDAPMapping содержит правило, отображаемый DN и его ревизию.
type LDAPMapping struct {
	LDAPMappingInput

	// ID — идентификатор правила.
	ID uuid.UUID `json:"id"`
	// ADGroupDN — текущий DN на момент сохранения правила.
	ADGroupDN string `json:"ad_group_dn"`
	// Revision — версия правила для условного изменения.
	Revision int64 `json:"revision"`
}

// LDAPMappingPreview содержит группы каталога и вычисленные права.
type LDAPMappingPreview struct {
	// ADGroups — группы, найденные в AD.
	ADGroups []ldap.Group `json:"ad_groups"`
	// Role — вычисленная роль или none.
	Role string `json:"role"`
	// Groups — назначаемые группы доступа.
	Groups []uuid.UUID `json:"groups"`
	// Permissions — назначаемые полномочия редактора.
	Permissions []string `json:"permissions"`
}

// SetLDAPMappingDirectory включает чтение AD для операций с сопоставлениями.
func (a *Admin) SetLDAPMappingDirectory(directory ldap.MappingDirectory) {
	a.ldapDirectory = directory
}

// ListLDAPMappings возвращает страницу правил и общее число правил.
func (a *Admin) ListLDAPMappings(
	ctx context.Context,
	limit int32,
	offset int64,
) ([]LDAPMapping, int64, error) {
	q := sqlcgen.New(a.pool)

	total, err := q.CountLDAPMappings(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count LDAP mappings: %w", err)
	}

	rows, err := q.ListLDAPMappingsPage(
		ctx,
		sqlcgen.ListLDAPMappingsPageParams{Limit: limit, Offset: offset},
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list LDAP mappings page: %w", err)
	}

	out := make([]LDAPMapping, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLDAPMapping(row))
	}

	return out, total, nil
}

// GetLDAPMapping возвращает правило по ID.
func (a *Admin) GetLDAPMapping(
	ctx context.Context,
	id uuid.UUID,
) (LDAPMapping, error) {
	return getLDAPMapping(
		ctx,
		sqlcgen.New(a.pool),
		pgtype.UUID{Bytes: id, Valid: true},
	)
}

// CreateLDAPMapping добавляет правило и пересчитывает права LDAP-учёток.
func (a *Admin) CreateLDAPMapping(
	ctx context.Context,
	input LDAPMappingInput,
) (LDAPMapping, error) {
	return a.saveLDAPMapping(ctx, uuid.New(), nil, input)
}

// UpdateLDAPMapping заменяет правило под If-Match и пересчитывает права LDAP-учёток.
func (a *Admin) UpdateLDAPMapping(
	ctx context.Context, id uuid.UUID, revision int64, input LDAPMappingInput,
) (LDAPMapping, error) {
	return a.saveLDAPMapping(ctx, id, &revision, input)
}

// DeleteLDAPMapping удаляет правило под If-Match и пересчитывает права LDAP-учёток.
func (a *Admin) DeleteLDAPMapping(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	return store.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		if _, err := q.BumpLDAPMappingsRevision(ctx); err != nil {
			return fmt.Errorf("bump LDAP mappings revision: %w", err)
		}

		mappingID := pgtype.UUID{Bytes: id, Valid: true}

		current, err := ldapMappingAtRevision(ctx, q, mappingID, revision)
		if err != nil {
			return err
		}

		n, err := q.DeleteLDAPMapping(
			ctx,
			sqlcgen.DeleteLDAPMappingParams{ID: mappingID, Revision: revision},
		)
		if err != nil {
			return fmt.Errorf("delete LDAP mapping: %w", err)
		}

		if n == 0 {
			return models.ErrNotFound
		}

		return a.finishLDAPMappingChange(
			ctx,
			q,
			"ldap_mapping.delete",
			id,
			current,
			nil,
		)
	})
}

// PreviewLDAPMapping вычисляет права по текущим группам AD и пишет событие аудита.
func (a *Admin) PreviewLDAPMapping(
	ctx context.Context,
	login string,
) (LDAPMappingPreview, error) {
	login = NormalizeLogin(login)
	if !validLDAPLogin(login) {
		return LDAPMappingPreview{}, invalidFieldErr(
			"login",
			"length",
			"login must be 1 to 256 characters",
		)
	}

	if a.ldapDirectory == nil {
		return LDAPMappingPreview{}, ErrLDAPUnavailable
	}

	user, err := a.ldapDirectory.LookupLogin(login)
	if err != nil {
		if errors.Is(err, ldap.ErrNotFound) {
			return LDAPMappingPreview{}, models.ErrNotFound
		}

		return LDAPMappingPreview{}, fmt.Errorf(
			"preview LDAP login: %w: %w",
			ErrLDAPUnavailable,
			err,
		)
	}

	q := sqlcgen.New(a.pool)

	mappings, err := loadLDAPMappings(ctx, q)
	if err != nil {
		return LDAPMappingPreview{}, err
	}

	rights := ldap.Compute(user.Groups, mappings)

	if auditErr := audit.Write(ctx, q, audit.Event{
		Action:     "ldap_mapping.preview",
		ObjectType: "ldap_mapping",
		Result:     audit.ResultSuccess,
	}); auditErr != nil {
		return LDAPMappingPreview{}, auditErr
	}

	return LDAPMappingPreview{
		ADGroups: append(
			[]ldap.Group{},
			user.Groups...),
		Role: ldapRole(rights),
		Groups: append(
			[]uuid.UUID{},
			rights.Groups...),
		Permissions: nonEmpty(rights.Permissions),
	}, nil
}

// saveLDAPMapping проверяет каталог до транзакции, а условие записи повторно в транзакции.
func (a *Admin) saveLDAPMapping(
	ctx context.Context, id uuid.UUID, revision *int64, input LDAPMappingInput,
) (LDAPMapping, error) {
	mappingID := pgtype.UUID{Bytes: id, Valid: true}
	if revision != nil {
		if _, err := ldapMappingAtRevision(
			ctx,
			sqlcgen.New(a.pool),
			mappingID,
			*revision,
		); err != nil {
			return LDAPMapping{}, err
		}
	}

	groupID, validationErr := validateLDAPMappingInput(input)
	if validationErr != nil {
		return LDAPMapping{}, validationErr
	}

	dn, lookupErr := a.lookupLDAPMappingDN(input.ADGroupGUID)
	if lookupErr != nil {
		return LDAPMapping{}, lookupErr
	}

	var out LDAPMapping

	txErr := store.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		if _, err := q.BumpLDAPMappingsRevision(ctx); err != nil {
			return fmt.Errorf("bump LDAP mappings revision: %w", err)
		}

		var current LDAPMapping

		if revision != nil {
			previous, err := ldapMappingAtRevision(ctx, q, mappingID, *revision)
			if err != nil {
				return err
			}

			current = previous
		}

		if input.AccessGroupID != nil {
			if err := checkLDAPMappingAccessGroup(ctx, q, groupID); err != nil {
				return err
			}
		}

		guid := pgtype.UUID{Bytes: input.ADGroupGUID, Valid: true}
		if revision == nil {
			row, err := q.CreateLDAPMapping(
				ctx,
				sqlcgen.CreateLDAPMappingParams{
					ID:            mappingID,
					AdGroupGuid:   guid,
					AdGroupDn:     dn,
					Kind:          input.Kind,
					Role:          input.Role,
					AccessGroupID: groupID,
					Permission:    input.Permission,
				},
			)
			if err != nil {
				return fmt.Errorf("create LDAP mapping: %w", err)
			}

			out = toLDAPMapping(row)

			return a.finishLDAPMappingChange(
				ctx,
				q,
				"ldap_mapping.create",
				id,
				nil,
				out,
			)
		}

		row, err := q.UpdateLDAPMapping(ctx, sqlcgen.UpdateLDAPMappingParams{
			ID:            mappingID,
			AdGroupGuid:   guid,
			AdGroupDn:     dn,
			Kind:          input.Kind,
			Role:          input.Role,
			AccessGroupID: groupID,
			Permission:    input.Permission,
			Revision:      *revision,
		})
		if err != nil {
			return fmt.Errorf("update LDAP mapping: %w", err)
		}

		out = toLDAPMapping(row)

		return a.finishLDAPMappingChange(
			ctx,
			q,
			"ldap_mapping.update",
			id,
			current,
			out,
		)
	})
	if txErr != nil {
		return LDAPMapping{}, txErr
	}

	return out, nil
}

// lookupLDAPMappingDN возвращает отображаемое имя проверенной группы AD.
func (a *Admin) lookupLDAPMappingDN(guid uuid.UUID) (string, error) {
	if a.ldapDirectory == nil {
		return "", ErrLDAPUnavailable
	}

	group, err := a.ldapDirectory.LookupGroup(guid)
	if errors.Is(err, ldap.ErrNotFound) {
		return "", invalidFieldErr(
			"ad_group_guid",
			"unknown",
			"AD group was not found",
		)
	}

	if err != nil {
		return "", fmt.Errorf(
			"lookup AD group: %w: %w",
			ErrLDAPUnavailable,
			err,
		)
	}

	return group.DN, nil
}

// ldapMappingAtRevision проверяет существование и условие записи.
func ldapMappingAtRevision(
	ctx context.Context, q *sqlcgen.Queries, id pgtype.UUID, revision int64,
) (LDAPMapping, error) {
	mapping, err := getLDAPMapping(ctx, q, id)
	if err != nil {
		return LDAPMapping{}, err
	}

	if mapping.Revision != revision {
		return LDAPMapping{}, &store.VersionConflictError{
			Current: mapping.Revision,
		}
	}

	return mapping, nil
}

// getLDAPMapping загружает правило в пределах переданного запроса или транзакции.
func getLDAPMapping(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) (LDAPMapping, error) {
	row, err := q.GetLDAPMappingByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return LDAPMapping{}, models.ErrNotFound
	}

	if err != nil {
		return LDAPMapping{}, fmt.Errorf("get LDAP mapping: %w", err)
	}

	return toLDAPMapping(row), nil
}

// toLDAPMapping сохраняет принадлежность поля назначения конкретному виду правила.
func toLDAPMapping(row sqlcgen.LdapMapping) LDAPMapping {
	out := LDAPMapping{
		ID:          row.ID.Bytes,
		ADGroupDN:   row.AdGroupDn,
		Revision:    row.Revision,
		ADGroupGUID: row.AdGroupGuid.Bytes,
		Kind:        row.Kind,
		Role:        row.Role,
		Permission:  row.Permission,
	}
	if row.AccessGroupID.Valid {
		groupID := uuid.UUID(row.AccessGroupID.Bytes)

		out.AccessGroupID = &groupID
	}

	return out
}

// validateLDAPMappingInput проверяет цель сопоставления до обращения к каталогу.
func validateLDAPMappingInput(input LDAPMappingInput) (pgtype.UUID, error) {
	var groupID pgtype.UUID

	if input.ADGroupGUID == uuid.Nil {
		return groupID, invalidFieldErr(
			"ad_group_guid",
			"required",
			"AD group GUID is required",
		)
	}

	if (input.Kind == keyRole) != (input.Role != nil) ||
		(input.Kind == "access_group") != (input.AccessGroupID != nil) ||
		(input.Kind == "permission") != (input.Permission != nil) {
		return groupID, invalidFieldErr(
			"kind",
			"invalid",
			"exactly one target matching kind is required",
		)
	}

	switch input.Kind {
	case keyRole:
		if !knownRole(*input.Role) {
			return groupID, unknownRoleErr(*input.Role)
		}

	case "access_group":
		if *input.AccessGroupID == uuid.Nil {
			return groupID, invalidFieldErr(
				"access_group_id",
				"required",
				"access group ID is required",
			)
		}

		groupID = pgtype.UUID{Bytes: *input.AccessGroupID, Valid: true}

	case "permission":
		if !isCapability(Perm(*input.Permission)) {
			return groupID, invalidFieldErr(
				"permission",
				"unknown",
				"unknown permission",
			)
		}

	default:
		return groupID, invalidFieldErr(
			"kind",
			"unknown",
			"unknown mapping kind",
		)
	}

	return groupID, nil
}

// checkLDAPMappingAccessGroup проверяет существование цели под общей блокировкой сопоставлений.
func checkLDAPMappingAccessGroup(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) error {
	_, err := q.GetAccessGroupByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidFieldErr(
			"access_group_id",
			"unknown",
			"access group was not found",
		)
	}

	if err != nil {
		return fmt.Errorf("get access group: %w", err)
	}

	return nil
}

// finishLDAPMappingChange пересчитывает права и пишет аудит в транзакции изменения правила.
func (a *Admin) finishLDAPMappingChange(
	ctx context.Context,
	q *sqlcgen.Queries,
	action string,
	id uuid.UUID,
	old, updated any,
) error {
	if err := a.recalculateLDAPAccounts(ctx, q); err != nil {
		return err
	}

	details, err := audit.Diff(
		old,
		updated,
		"ad_group_guid",
		"ad_group_dn",
		"kind",
		keyRole,
		"access_group_id",
		"permission",
	)
	if err != nil {
		return err
	}

	return audit.Write(ctx, q, audit.Event{
		Action:     action,
		ObjectType: "ldap_mapping",
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
		Details:    details,
	})
}
