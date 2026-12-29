package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrGroupNameTaken — имя группы занято другой группой без учёта регистра
// (access groups); обработчик отвечает 409 name_taken.
var ErrGroupNameTaken = errors.New("group name already taken")

// Константы ниже задают имена и связи групп доступа.
const (
	// maxGroupNameLen — максимум символов в имени группы.
	maxGroupNameLen = 128

	// objGroup — ObjectType событий аудита групп.
	objGroup = "group"

	// keyAccounts — число затронутых учёток в деталях group.delete.
	keyAccounts = "accounts"
)

// Group — группа доступа: имя уникально без учёта регистра (name_norm —
// имя в нижнем регистре), переименование не меняет ID и назначений.
type Group struct {
	// ID — уникальный идентификатор записи.
	ID uuid.UUID
	// Name — отображаемое имя.
	Name string
	// Description поясняет участникам назначение группы.
	Description string
	// Revision — версия записи для проверки конкурентного изменения.
	Revision int64
	// CreatedAt — время создания записи.
	CreatedAt time.Time
}

// Groups — ведение групп доступа (access groups): список, создание,
// чтение, изменение, удаление. Каждое изменение — одна транзакция
// с аудитом; актор берётся из ctx (audit.WithActor).
type Groups struct {
	// pool — доступ к базе данных.
	pool SessionDB
}

// NewGroups создаёт Groups на пуле.
func NewGroups(pool SessionDB) *Groups {
	return &Groups{pool: pool}
}

// List возвращает все группы, отсортированные по имени (access groups).
// Пагинации нет: список групп мал, клиент получает его целиком.
func (g *Groups) List(ctx context.Context) ([]Group, error) {
	return g.list(ctx, false)
}

func (g *Groups) AlertGroups(
	ctx context.Context,
) ([]Group, error) {
	return g.list(ctx, true)
}

func (g *Groups) list(ctx context.Context, alerts bool) ([]Group, error) {
	q := sqlcgen.New(g.pool)

	var (
		rows []sqlcgen.AccessGroup
		err  error
	)

	if alerts {
		principal, _ := PrincipalFrom(ctx)

		rows, err = q.ListAlertGroups(
			ctx,
			pgtype.UUID{Bytes: principal.AccountID, Valid: true},
		)
	} else {
		rows, err = q.ListAccessGroups(ctx)
	}

	if err != nil {
		return nil, fmt.Errorf("list access groups: %w", err)
	}

	out := make([]Group, 0, len(rows))

	for _, r := range rows {
		out = append(out, toGroup(r))
	}

	return out, nil
}

// Get возвращает группу; её нет — models.ErrNotFound.
func (g *Groups) Get(ctx context.Context, id uuid.UUID) (Group, error) {
	row, err := sqlcgen.New(g.pool).GetAccessGroupByID(
		ctx, pgtype.UUID{Bytes: id, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Group{}, models.ErrNotFound
	}

	if err != nil {
		return Group{}, fmt.Errorf("get access group: %w", err)
	}

	return toGroup(row), nil
}

// Create создаёт группу в одной транзакции: имя обрезается и проверяется
// до транзакции (1–128 символов, иначе *httplib.HTTPError 422 по полю
// name), name_norm — имя в нижнем регистре. Дубль без учёта регистра —
// ErrGroupNameTaken: нарушением уникальности name_norm ловится и гонка
// с параллельным созданием, поэтому pre-check не нужен.
func (g *Groups) Create(
	ctx context.Context,
	name, description string,
	changes ...GroupMemberChange,
) (Group, error) {
	name = strings.TrimSpace(name)

	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}

	var out Group

	if err := db.ExecTx(ctx, g.pool, func(q *sqlcgen.Queries) error {
		if err := lockGroupMembers(ctx, q, changes, true); err != nil {
			return err
		}

		row, err := q.CreateAccessGroup(ctx, sqlcgen.CreateAccessGroupParams{
			ID:          pgtype.UUID{Bytes: uuid.New(), Valid: true},
			Name:        name,
			NameNorm:    strings.ToLower(name),
			Description: description,
		})
		if err != nil {
			return groupTaken(err, "create access group")
		}

		details := descriptionAudit("", description)
		if err := applyGroupMembers(
			ctx,
			q,
			row.ID,
			changes,
			details,
		); err != nil {
			return err
		}

		if err := writeGroupAudit(ctx, q, "group.create", name,
			nil, grpDiff{Name: name}, details,
		); err != nil {
			return err
		}

		out = toGroup(row)

		return nil
	}); err != nil {
		return Group{}, err
	}

	return out, nil
}

// Update меняет имя и описание группы в одной транзакции: If-Match по ревизии
// (чужая — *models.VersionConflictError). Неуказанные назначения сохраняются.
// Имя уникально без учёта регистра: чужое имя — ErrGroupNameTaken,
// собственное (в любом регистре) — не ошибка, ревизия растёт. Группы нет —
// models.ErrNotFound.
func (g *Groups) Update(
	ctx context.Context,
	id uuid.UUID,
	expectedRevision int64,
	name string,
	description *string,
	changes ...GroupMemberChange,
) (Group, error) {
	name = strings.TrimSpace(name)

	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}

	norm := strings.ToLower(name)

	var out Group

	if err := db.ExecTx(ctx, g.pool, func(q *sqlcgen.Queries) error {
		if err := lockGroupMembers(ctx, q, changes, false); err != nil {
			return err
		}

		gid := pgtype.UUID{Bytes: id, Valid: true}

		// Pre-check дубля с исключением собственной группы: своё имя —
		// no-op переименование, чужое — ErrGroupNameTaken.
		other, err := q.GetAccessGroupIDByNameNorm(ctx, norm)
		switch {
		case err == nil && uuid.UUID(other.Bytes) != id:
			return ErrGroupNameTaken

		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("get access group by name: %w", err)
		}

		// Имя для аудита и ревизия — одним чтением; защита от гонки —
		// условие revision в самом обновлении.
		cur, err := q.GetAccessGroupByID(ctx, gid)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("get access group: %w", err)
		}

		if cur.Revision != expectedRevision {
			return &models.VersionConflictError{Current: cur.Revision}
		}

		if description == nil {
			description = &cur.Description
		}

		row, err := q.UpdateAccessGroup(ctx, sqlcgen.UpdateAccessGroupParams{
			Description: *description,
			ID:          gid,
			Name:        name,
			NameNorm:    norm,
			Revision:    cur.Revision,
		})
		if err != nil {
			// Ревизию под этим запросом успел сменить другой: ErrNoRows.
			if errors.Is(err, pgx.ErrNoRows) {
				return &models.VersionConflictError{Current: cur.Revision}
			}

			// Гонка с параллельным созданием такого же имени.
			return groupTaken(err, "update access group")
		}

		details := descriptionAudit(cur.Description, row.Description)
		if err := applyGroupMembers(
			ctx,
			q,
			row.ID,
			changes,
			details,
		); err != nil {
			return err
		}

		if err := writeGroupAudit(
			ctx,
			q,
			"group.update",
			name,
			grpDiff{Name: cur.Name},
			grpDiff{Name: name},
			details,
		); err != nil {
			return err
		}

		out = toGroup(row)

		return nil
	}); err != nil {
		return Group{}, err
	}

	return out, nil
}

// Delete повышает ревизии связанных учёток и отчётов перед удалением группы.
// Связи удаляются каскадно в той же транзакции. Число затронутых учёток
// входит в событие group.delete. Отсутствующая группа даёт models.ErrNotFound.
func (g *Groups) Delete(
	ctx context.Context,
	id uuid.UUID,
	expected int64,
) error {
	return db.ExecTx(ctx, g.pool, func(q *sqlcgen.Queries) error {
		// Каскад меняет сопоставления, поэтому блокируем их до учёток.
		if _, err := q.BumpLDAPMappingsRevision(ctx); err != nil {
			return fmt.Errorf("bump LDAP mappings revision: %w", err)
		}

		gid := pgtype.UUID{Bytes: id, Valid: true}

		_, err := q.GetAccessGroupByID(ctx, gid)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("get access group: %w", err)
		}

		accs, err := q.ListGroupAccountIDs(ctx, gid)
		if err != nil {
			return fmt.Errorf("list group account ids: %w", err)
		}

		// Порядок блокировок учёток совпадает с изменением состава.
		actor, _ := PrincipalFrom(ctx)
		ids := append(
			slices.Clone(accs),
			pgtype.UUID{Bytes: actor.AccountID, Valid: true},
		)

		if _, err = q.LockGroupAccounts(ctx, ids); err != nil {
			return fmt.Errorf("lock group accounts: %w", err)
		}

		if permErr := CheckMutationPermission(
			ctx,
			q,
			PermUsersManage,
		); permErr != nil {
			return permErr
		}

		// Ревизии затронутых учёток растут до удаления группы: после
		// фиксации клиент перечитает учётки уже без этой группы.
		if _, berr := q.BumpAccountsRevision(ctx, accs); berr != nil {
			return fmt.Errorf("bump accounts revision: %w", berr)
		}

		// Новые связи с отчётами берут блокировку группы до блокировки отчёта.
		if lockErr := q.LockAccessGroupForDelete(ctx, gid); lockErr != nil {
			return fmt.Errorf("lock access group for deletion: %w", lockErr)
		}

		if bumpErr := q.BumpReportsRevisionForGroup(ctx, gid); bumpErr != nil {
			return fmt.Errorf("bump reports revision: %w", bumpErr)
		}

		if bumpErr := q.BumpDeliveryAccessForGroup(ctx, gid); bumpErr != nil {
			return fmt.Errorf("bump delivery access revisions: %w", bumpErr)
		}

		if bumpErr := q.BumpSourceAccessForGroup(ctx, gid); bumpErr != nil {
			return fmt.Errorf("bump source access revisions: %w", bumpErr)
		}

		if bumpErr := q.BumpScriptAccessForGroup(ctx, gid); bumpErr != nil {
			return fmt.Errorf("bump script access revisions: %w", bumpErr)
		}

		// Ревизии связанных объектов поднимут триггеры при удалении группы.
		if lockErr := q.LockExplorationsForGroup(ctx, gid); lockErr != nil {
			return fmt.Errorf(
				"lock explorations for group removal: %w",
				lockErr,
			)
		}

		if lockErr := q.LockLibraryPanelsForGroup(ctx, gid); lockErr != nil {
			return fmt.Errorf(
				"lock library panels for group removal: %w",
				lockErr,
			)
		}

		if lockErr := q.LockDatasetsForGroup(ctx, gid); lockErr != nil {
			return fmt.Errorf("lock datasets for group removal: %w", lockErr)
		}

		if lockErr := q.LockDashboardsForGroup(ctx, gid); lockErr != nil {
			return fmt.Errorf("lock dashboards for group removal: %w", lockErr)
		}

		impact, members, err := groupImpact(ctx, q, gid)
		if err != nil {
			return err
		}

		if impact.Revision != expected ||
			!slices.EqualFunc(
				accs,
				members,
				func(a pgtype.UUID, b uuid.UUID) bool { return a.Bytes == b },
			) {
			return ErrGroupImpactChanged
		}

		if impact.Blocked {
			return ErrGroupInUse
		}

		n, err := q.DeleteAccessGroup(ctx, gid)
		if err != nil {
			return fmt.Errorf("delete access group: %w", err)
		}

		if n == 0 {
			return models.ErrNotFound
		}

		return writeGroupAudit(ctx, q, "group.delete", impact.Name,
			nil, nil, map[string]any{keyAccounts: len(accs)})
	})
}

// toGroup — строка чтения группы в снимок ответа.
func toGroup(row sqlcgen.AccessGroup) Group {
	return Group{
		ID:          uuid.UUID(row.ID.Bytes),
		Name:        row.Name,
		Description: row.Description,
		Revision:    row.Revision,
		CreatedAt:   row.CreatedAt.Time,
	}
}

// grpDiff — поля группы для audit.Diff.
type grpDiff struct {
	// Name — отображаемое имя.
	Name string `json:"name"`
}

// descriptionAudit отмечает изменение, не сохраняя пользовательский текст в аудите.
func descriptionAudit(before, after string) map[string]any {
	if before == after {
		return map[string]any{}
	}

	return map[string]any{"description_changed": true}
}

// writeGroupAudit пишет событие аудита группы: диф имени (create — старое
// nil, как account.create; update — старое и новое имя, равные дают пустой
// диф, как при переименовании в собственное имя), objectKey — имя группы,
// extra — дополнительные детали (число учёток при delete).
func writeGroupAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	action, objectKey string,
	old, updated any,
	extra map[string]any,
) error {
	details, err := audit.Diff(old, updated, "name")
	if err != nil {
		return err
	}

	maps.Copy(details, extra)

	return audit.Write(ctx, q, audit.Event{
		Action: action, ObjectType: objGroup,
		ObjectKey: objectKey, Result: audit.ResultSuccess, Details: details,
	})
}

// groupTaken переводит нарушение уникальности name_norm в
// ErrGroupNameTaken; остальная ошибка оборачивается с именем операции.
func groupTaken(err error, op string) error {
	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		return ErrGroupNameTaken
	}

	return fmt.Errorf("%s: %w", op, err)
}

// validateGroupName проверяет уже обрезанное имя: 1–128 символов;
// иначе *httplib.HTTPError 422 по полю name.
func validateGroupName(name string) error {
	if name == "" {
		return invalidFieldErr("name", "required",
			"group name must not be empty")
	}

	if utf8.RuneCountInString(name) > maxGroupNameLen {
		return invalidFieldErr("name", "length",
			"group name must be at most 128 characters")
	}

	return nil
}
