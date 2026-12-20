// Package auth проверяет учётные данные и права пользователей.
package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"prism/internal/audit"
	"prism/internal/auth/ldap"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Ошибки обозначают причины отказа в административных операциях.
var (
	// ErrLastLocalAdmin — изменение привело бы к нулю включённых local-admin
	// транзакция откатывается, обработчик отвечает
	// 409 last_local_admin.
	ErrLastLocalAdmin = errors.New("last enabled local admin")

	// ErrSelfModification — админ меняет роль или флаг disabled собственной
	// учётки; обработчик отвечает 409 self_modification_forbidden.
	ErrSelfModification = errors.New("self modification forbidden")

	// ErrLdapImmutable — попытка изменить поля ldap-учётки, кроме disabled
	// (эти поля определяет AD); обработчик отвечает 422.
	ErrLdapImmutable = errors.New("ldap account is immutable except disabled")

	// ErrLoginTaken — логин уже занят другой учёткой; обработчик
	// отвечает 409 login_taken.
	ErrLoginTaken = errors.New("login already taken")
)

// Константы ниже задают безопасное изменение учётных записей администратором.
const (
	// pgUniqueViolation — код ошибки PostgreSQL «нарушение уникальности»:
	// коллизия логина при создании учётки.
	pgUniqueViolation = "23505"

	// objSession — тип объекта в аудите завершения сессий.
	objSession = "session"

	// keySessions — количество завершённых сессий в деталях аудита.
	keySessions = "sessions"
	// keyAPITokens — количество отозванных API-токенов в деталях аудита.
	keyAPITokens = "api_tokens"
	// keyLinkCodes — количество отозванных кодов привязки в деталях аудита.
	keyLinkCodes = "link_codes"
	// keyPublicLinks — количество отозванных публичных ссылок в деталях аудита.
	keyPublicLinks = "public_links"

	// keyReason — причина отзыва в деталях аудита.
	keyReason = "reason"
	// keyRole — поле роли в проверках и аудите учёток и сопоставлений.
	keyRole = "role"
)

// AccountGroup — привязка учётки к группе доступа в снимке AdminAccount.
type AccountGroup struct {
	// ID — уникальный идентификатор записи.
	ID uuid.UUID
	// Name — отображаемое имя.
	Name string
}

// AdminAccount — снимок учётки для админских чтений: логин, ФИО,
// источник, роль, полномочия, группы, флаги disabled/locked, последний вход.
type AdminAccount struct {
	// ID — уникальный идентификатор записи.
	ID uuid.UUID
	// Login — нормализованный логин учётной записи.
	Login string
	// DisplayName — отображаемое имя пользователя.
	DisplayName string
	// Email — адрес электронной почты.
	Email string
	// Source — источник учётной записи.
	Source string
	// Role — роль пользователя.
	Role string
	// Permissions — дополнительные полномочия учётной записи.
	Permissions []string
	// Disabled — признак отключённой учётной записи.
	Disabled bool
	// Locked — признак временной блокировки входа.
	Locked bool
	// MustChangePassword — признак обязательной смены пароля.
	MustChangePassword bool
	// TelegramLinked — признак привязки Telegram к учётке.
	TelegramLinked bool
	// LastLoginAt — время последнего успешного входа.
	LastLoginAt time.Time
	// CreatedAt — время создания записи.
	CreatedAt time.Time
	// Groups — группы доступа пользователя.
	Groups []AccountGroup
	// Revision — версия записи для проверки конкурентного изменения.
	Revision int64
}

// AdminListFilter — фильтры списка учёток; nil-поля не фильтруют.
type AdminListFilter struct {
	// Q — строка поиска по учётным записям.
	Q *string
	// Source — источник учётной записи.
	Source *string
	// Role — роль пользователя.
	Role *string
	// Disabled — признак отключённой учётной записи.
	Disabled *bool
	// Limit — максимальное число записей на странице.
	Limit int32
	// Offset — число пропускаемых записей.
	Offset int32
}

// AdminUpdate — полная замена изменяемых полей учётки или смена статуса LDAP.
// Login и source не изменяются; ExpectedRevision — ревизия для If-Match.
type AdminUpdate struct {
	// LDAPStatusOnly сохраняет поля и группы из заблокированной LDAP-учётки.
	LDAPStatusOnly bool
	// ExpectedRevision — версия, которую клиент ожидает изменить.
	ExpectedRevision int64
	// DisplayName — отображаемое имя пользователя.
	DisplayName string
	// Email — адрес электронной почты.
	Email string
	// Role — роль пользователя.
	Role string
	// Permissions — дополнительные полномочия учётной записи.
	Permissions []string
	// Disabled — признак отключённой учётной записи.
	Disabled bool
	// GroupIDs — идентификаторы групп доступа.
	GroupIDs []uuid.UUID
}

// AdminCreate — создание local-учётки: роль, stored-полномочия,
// группы и начальный пароль. Пароль хешируется и в аудит/логи не попадает.
type AdminCreate struct {
	// Login — нормализованный логин учётной записи.
	Login string
	// DisplayName — отображаемое имя пользователя.
	DisplayName string
	// Email — адрес электронной почты.
	Email string
	// Role — роль пользователя.
	Role string
	// Permissions — дополнительные полномочия учётной записи.
	Permissions []string
	// GroupIDs — идентификаторы групп доступа.
	GroupIDs []uuid.UUID
	// Password — пароль в открытом виде до хеширования.
	Password string
}

// accDiff — изменяемые поля учётки для audit.Diff.
type accDiff struct {
	// DisplayName — отображаемое имя пользователя.
	DisplayName string `json:"display_name"`
	// Email — адрес электронной почты.
	Email string `json:"email"`
	// Role — роль пользователя.
	Role string `json:"role"`
	// Permissions — дополнительные полномочия учётной записи.
	Permissions []string `json:"permissions"`
	// Groups — группы доступа пользователя.
	Groups []string `json:"groups"`
	// Disabled — признак отключённой учётной записи.
	Disabled bool `json:"disabled"`
}

// Admin — админские операции над учётками: правка, удаление, чтение
// Каждое изменение — одна транзакция с аудитом; актор берётся из контекста.
type Admin struct {
	// pool — доступ к базе данных.
	pool SessionDB
	// now — источник текущего времени.
	now func() time.Time
	// revoker отзывает выданные учётке доступы при её отключении, удалении
	// и потере эффективного publish_reports.
	revoker Revoker
	// ldapDirectory читает AD для ведения сопоставлений без пароля пользователя.
	ldapDirectory ldap.MappingDirectory
}

// NewAdmin создаёт Admin на пуле.
func NewAdmin(pool SessionDB) *Admin {
	a := &Admin{pool: pool, now: time.Now}
	// now читается при вызове: подмена a.now (в тестах) действует и на revoker.
	a.revoker = NewCredentialRevoker(func() time.Time { return a.now() })

	return a
}

// Update меняет учётку в одной транзакции: If-Match по ревизии,
// полный аудит изменений, полная замена групп (только local).
// Понижение или отключение local-admin сериализуется с удалением.
// Если после изменения нет включённых local-admin — ErrLastLocalAdmin
// и откат. Админ не может менять роль/флаг disabled себе — ErrSelfModification.
// У ldap-учётки меняется только disabled, остальное — ErrLdapImmutable.
// Отключение учётки отзывает её сессии, API-токены, коды привязки и публичные
// ссылки, потеря эффективного publish_reports — публичные ссылки;
// включение отозванное не возвращает.
// Отсутствующая учётка даёт [models.ErrNotFound], чужая ревизия —
// [models.VersionConflictError].
func (a *Admin) Update(
	ctx context.Context,
	actorID, accountID uuid.UUID,
	p AdminUpdate,
) (AdminAccount, error) {
	if p.LDAPStatusOnly {
		return a.updateTx(ctx, actorID, accountID, p, nil)
	}

	perms, err := validateAdminUpdate(p)
	if err != nil {
		return AdminAccount{}, err
	}

	// Повторяющиеся ID групп — ошибка клиента, а не PK-нарушение в БД.
	p.GroupIDs = dedupIDs(p.GroupIDs)

	return a.updateTx(ctx, actorID, accountID, p, perms)
}

// updateTx применяет AdminUpdate в одной транзакции: блокировка и проверки,
// обновление, группы, пересчёт админов, аудит и свежий снимок для ответа.
func (a *Admin) updateTx(
	ctx context.Context,
	actorID, accountID uuid.UUID,
	p AdminUpdate,
	perms []string,
) (AdminAccount, error) {
	var out AdminAccount

	if err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		accID := pgtype.UUID{Bytes: accountID, Valid: true}

		row, rev, err := readAccountForUpdate(ctx, q, accID, p.ExpectedRevision)
		if err != nil {
			return err
		}

		if p.LDAPStatusOnly {
			if row.Source != sourceLDAP {
				return invalidFieldErr(
					keyRole,
					"required",
					"local accounts require a full update",
				)
			}

			p.DisplayName, p.Email, p.Role = row.DisplayName, row.Email, row.Role
			perms = nonEmpty(row.Permissions)
		}

		if selfModification(actorID, accountID, row, p) {
			return ErrSelfModification
		}

		// Текущие группы нужны ldap-проверке (ручная правка групп ldap-учётки
		// запрещена) и дифу аудита local-учётки.
		oldGroups, err := q.ListAccountGroups(ctx, accID)
		if err != nil {
			return fmt.Errorf("list account groups: %w", err)
		}

		if p.LDAPStatusOnly {
			p.GroupIDs = make([]uuid.UUID, len(oldGroups))
			for i, group := range oldGroups {
				p.GroupIDs[i] = group.ID.Bytes
			}
		}

		demotes, err := checkAccountImmutable(row, p, perms, oldGroups)
		if err != nil {
			return err
		}

		groups, err := applyAdminUpdate(
			ctx, q, accID, rev, row, p, perms, demotes, oldGroups,
		)
		if err != nil {
			return err
		}

		// Отзыв доступов до аудита: количества — в деталях события.
		revoked, err := a.revokeForUpdate(ctx, q, accountID, row, p, perms)
		if err != nil {
			return err
		}

		// Свежий снимок учётки для ответа: last_login_at и created_at
		// запросом FOR UPDATE не читаются.
		fresh, err := q.GetAccountByID(ctx, accID)
		if err != nil {
			return fmt.Errorf("get account: %w", err)
		}

		if err := writeUpdateAudit(
			ctx, q, row.Login, row, oldGroups, p, perms, revoked,
		); err != nil {
			return err
		}

		out = a.snapshot(fresh, groups)

		return nil
	}); err != nil {
		return AdminAccount{}, err
	}

	return out, nil
}

// Delete удаляет учётку в одной транзакции: каскад БД чистит
// сессии, токены и группы, публичные ссылки создателя отзываются перед
// удалением строки. Себя удалить нельзя —
// ErrSelfModification. Удаление local-admin сериализуется с понижением.
// Если это последний включённый local-admin — ErrLastLocalAdmin
// и откат. Учётки нет — models.ErrNotFound.
func (a *Admin) Delete(
	ctx context.Context,
	actorID, accountID uuid.UUID,
) error {
	return db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		accID := pgtype.UUID{Bytes: accountID, Valid: true}

		row, err := lockAdminTarget(ctx, q, accID)
		if err != nil {
			return err
		}

		if actorID == accountID {
			return ErrSelfModification
		}

		protected := row.Source == sourceLocal && row.Role == RoleAdmin &&
			!row.Disabled

		if protected {
			if err = q.LockEnabledLocalAdmins(ctx); err != nil {
				return fmt.Errorf("lock enabled local admins: %w", err)
			}
		}

		// Ссылки создателя отзываются до удаления строки:
		// после DELETE отзыв по account_id не нашёл бы ссылок. Сессии,
		// токены и группы чистит каскад — credentials не отзываем.
		links, err := a.revoker.RevokePublicLinks(ctx, q, accountID)
		if err != nil {
			return fmt.Errorf("revoke public links: %w", err)
		}

		// Tombstone создаётся до удаления в той же транзакции: повторный вход не восстановит учётку.
		if row.Source == sourceLDAP {
			ldapRow, ldapErr := q.GetLDAPAccountForDeletion(ctx, accID)
			if ldapErr != nil {
				return fmt.Errorf(
					"get LDAP identity before deletion: %w",
					ldapErr,
				)
			}

			if !ldapRow.ObjectGuid.Valid {
				return errors.New("LDAP account has no objectGUID")
			}

			if tombstoneErr := q.CreateLDAPTombstone(
				ctx,
				sqlcgen.CreateLDAPTombstoneParams{
					ID:         pgtype.UUID{Bytes: uuid.New(), Valid: true},
					ObjectGuid: ldapRow.ObjectGuid, Login: ldapRow.Login,
					DeletedBy: pgtype.UUID{Bytes: actorID, Valid: true},
				},
			); tombstoneErr != nil {
				return fmt.Errorf("create LDAP tombstone: %w", tombstoneErr)
			}
		}

		if cancelErr := q.CancelQueuedAuthorRuns(ctx, accID); cancelErr != nil {
			return fmt.Errorf("cancel account runs: %w", cancelErr)
		}

		n, err := q.DeleteAccount(ctx, accID)
		if err != nil {
			return fmt.Errorf("delete account: %w", err)
		}

		if n == 0 {
			return models.ErrNotFound
		}

		return finishDelete(ctx, q, row, protected, links)
	})
}

// Get возвращает снимок учётки; её нет — models.ErrNotFound.
func (a *Admin) Get(
	ctx context.Context,
	accountID uuid.UUID,
) (AdminAccount, error) {
	q := sqlcgen.New(a.pool)
	accID := pgtype.UUID{Bytes: accountID, Valid: true}

	row, err := q.GetAccountByID(ctx, accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminAccount{}, models.ErrNotFound
	}

	if err != nil {
		return AdminAccount{}, fmt.Errorf("get account: %w", err)
	}

	groups, err := q.ListAccountGroups(ctx, accID)
	if err != nil {
		return AdminAccount{}, fmt.Errorf("list account groups: %w", err)
	}

	return a.snapshot(row, groups), nil
}

// List возвращает страницу учёток с группами и общее число по фильтру.
func (a *Admin) List(
	ctx context.Context,
	f AdminListFilter,
) ([]AdminAccount, int64, error) {
	q := sqlcgen.New(a.pool)

	total, err := q.CountAccounts(ctx, sqlcgen.CountAccountsParams{
		Q: f.Q, Source: f.Source, Role: f.Role, Disabled: f.Disabled,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count accounts: %w", err)
	}

	rows, err := q.ListAccounts(ctx, sqlcgen.ListAccountsParams{
		Q: f.Q, Source: f.Source, Role: f.Role, Disabled: f.Disabled,
		Offset: f.Offset, Limit: f.Limit,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list accounts: %w", err)
	}

	if len(rows) == 0 {
		return []AdminAccount{}, total, nil
	}

	ids := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}

	groups, err := q.ListAccountGroupsForAccounts(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("list account groups: %w", err)
	}

	byAccount := make(map[pgtype.UUID][]sqlcgen.ListAccountGroupsRow)
	for _, group := range groups {
		byAccount[group.AccountID] = append(
			byAccount[group.AccountID],
			sqlcgen.ListAccountGroupsRow{ID: group.ID, Name: group.Name},
		)
	}

	items := make([]AdminAccount, len(rows))
	for i, row := range rows {
		items[i] = a.snapshot(sqlcgen.GetAccountByIDRow(row), byAccount[row.ID])
	}

	return items, total, nil
}

// Create создаёт local-учётку в одной транзакции: логин
// нормализуется и проверяется, начальный пароль хешируется с флагом
// обязательной смены при первом входе, группы назначаются сразу (только
// существующие ID). Занятый логин — ErrLoginTaken; невалидные логин, пароль,
// роль или полномочия, несуществующая группа — *httplib.HTTPError 422.
// Пароль в аудит и логи не попадает; актор берётся из ctx (audit.WithActor).
func (a *Admin) Create(
	ctx context.Context,
	p AdminCreate,
) (AdminAccount, error) {
	p.Login = NormalizeLogin(p.Login)
	p.GroupIDs = dedupIDs(p.GroupIDs)

	perms, err := validateAdminCreate(p)
	if err != nil {
		return AdminAccount{}, err
	}

	hash, err := HashPassword(p.Password)
	if err != nil {
		return AdminAccount{}, fmt.Errorf("hash password: %w", err)
	}

	var out AdminAccount

	if err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		accID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

		if err := checkGroupsExist(ctx, q, p.GroupIDs); err != nil {
			return err
		}

		if _, err := q.CreateAccount(ctx, sqlcgen.CreateAccountParams{
			ID: accID, Login: p.Login, DisplayName: p.DisplayName,
			Email: p.Email, Source: sourceLocal, Role: p.Role,
			Permissions: perms, PasswordHash: &hash,
			MustChangePassword: true,
		}); err != nil {
			var pgErr *pgconn.PgError

			if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
				return ErrLoginTaken
			}

			return fmt.Errorf("create account: %w", err)
		}

		for _, gid := range p.GroupIDs {
			if err := q.AddAccountGroup(ctx, sqlcgen.AddAccountGroupParams{
				AccountID: accID,
				GroupID:   pgtype.UUID{Bytes: gid, Valid: true},
			}); err != nil {
				return fmt.Errorf("add account group: %w", err)
			}
		}

		// Свежий снимок для ответа: created_at и начальная ревизия — из БД.
		fresh, err := q.GetAccountByID(ctx, accID)
		if err != nil {
			return fmt.Errorf("get account: %w", err)
		}

		groups, err := q.ListAccountGroups(ctx, accID)
		if err != nil {
			return fmt.Errorf("list account groups: %w", err)
		}

		if err := writeCreateAudit(ctx, q, p); err != nil {
			return err
		}

		out = a.snapshot(fresh, groups)

		return nil
	}); err != nil {
		return AdminAccount{}, err
	}

	return out, nil
}

// Unlock снимает временную блокировку входа в одной транзакции:
// failed_logins = 0, locked_until = NULL; аудит account.unlock. Учётки нет —
// models.ErrNotFound.
func (a *Admin) Unlock(ctx context.Context, accountID uuid.UUID) error {
	return db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		accID := pgtype.UUID{Bytes: accountID, Valid: true}

		row, err := accountForUpdate(ctx, q, accID)
		if err != nil {
			return err
		}

		if err := q.UnlockAccount(ctx, accID); err != nil {
			return fmt.Errorf("unlock account: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "account.unlock", ObjectType: objAccount,
			ObjectKey: row.Login, Result: audit.ResultSuccess,
		})
	})
}

// EvictAccountSessions завершает все сессии учётки в одной транзакции
// — только сессии, API-токены не
// трогаются; количество — в деталях события session.evict. Учётки нет —
// models.ErrNotFound.
func (a *Admin) EvictAccountSessions(
	ctx context.Context,
	accountID uuid.UUID,
) error {
	return db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		accID := pgtype.UUID{Bytes: accountID, Valid: true}

		row, err := accountForUpdate(ctx, q, accID)
		if err != nil {
			return err
		}

		n, err := q.DeleteAccountSessions(ctx, accID)
		if err != nil {
			return fmt.Errorf("delete account sessions: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "session.evict", ObjectType: objSession,
			ObjectKey: row.Login, Result: audit.ResultSuccess,
			Details: map[string]any{keyReason: "admin", keySessions: int(n)},
		})
	})
}

// validateAdminCreate проверяет логин, пароль, роль и полномочия до
// транзакции и нормализует пустой набор полномочий (NULL и [] в аудите
// не различаются).
func validateAdminCreate(p AdminCreate) ([]string, error) {
	if !ValidLogin(p.Login) {
		return nil, invalidFieldErr("login", "format",
			"login must be 3 to 64 characters of a-z, 0-9, '.', '_', '-'")
	}

	if err := ValidatePassword(p.Password); err != nil {
		code := "length"
		if errors.Is(err, ErrPasswordInvalid) {
			code = "invalid"
		}

		return nil, invalidFieldErr("password", code,
			"password must be 12 to 128 characters and at most 512 bytes")
	}

	if !knownRole(p.Role) {
		return nil, unknownRoleErr(p.Role)
	}

	if e := ValidatePermissions(p.Role, p.Permissions); e != nil {
		return nil, e
	}

	return nonEmpty(p.Permissions), nil
}

// checkGroupsExist проверяет каждую группу на существование: неизвестный ID —
// 422 validation_failed по полю groups.
func checkGroupsExist(
	ctx context.Context,
	q *sqlcgen.Queries,
	ids []uuid.UUID,
) error {
	for _, id := range ids {
		_, err := q.GetAccessGroupByID(
			ctx, pgtype.UUID{Bytes: id, Valid: true},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalidFieldErr("groups", "unknown",
				fmt.Sprintf("unknown access group %s", id))
		}

		if err != nil {
			return fmt.Errorf("get access group: %w", err)
		}
	}

	return nil
}

// dedupIDs убирает повторяющиеся ID групп, сохраняя порядок.
func dedupIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) < 2 {
		return ids
	}

	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))

	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}

		seen[id] = struct{}{}
		out = append(out, id)
	}

	return out
}

// accCreateDiff — поля создаваемой учётки для audit.Diff; пароль и его хеш
// сюда не входят.
type accCreateDiff struct {
	// Login — нормализованный логин учётной записи.
	Login string `json:"login"`
	// Role — роль пользователя.
	Role string `json:"role"`
	// Source — источник учётной записи.
	Source string `json:"source"`
	// MustChangePassword — признак обязательной смены пароля.
	MustChangePassword bool `json:"must_change_password"`
}

// writeCreateAudit пишет событие account.create без пароля и его хеша.
func writeCreateAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	p AdminCreate,
) error {
	details, err := audit.Diff(
		nil,
		accCreateDiff{
			Login: p.Login, Role: p.Role, Source: sourceLocal,
			MustChangePassword: true,
		},
		"login", keyRole, "source", "must_change_password",
	)
	if err != nil {
		return err
	}

	return audit.Write(ctx, q, audit.Event{
		Action: "account.create", ObjectType: objAccount,
		ObjectKey: p.Login, Result: audit.ResultSuccess, Details: details,
	})
}

// invalidFieldErr — 422 validation_failed по единственному полю.
// validateAdminUpdate проверяет роль и полномочия до транзакции и нормализует
// пустой набор полномочий: NULL и пустой массив в дифе аудита не различаются.
func validateAdminUpdate(p AdminUpdate) ([]string, error) {
	if !knownRole(p.Role) {
		return nil, unknownRoleErr(p.Role)
	}

	if e := ValidatePermissions(p.Role, p.Permissions); e != nil {
		return nil, e
	}

	perms := p.Permissions
	if perms == nil {
		perms = []string{}
	}

	return perms, nil
}

// accountForUpdate читает учётку под блокировкой; её нет — models.ErrNotFound.
func accountForUpdate(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
) (sqlcgen.GetAccountByIDForUpdateRow, error) {
	row, err := q.GetAccountByIDForUpdate(ctx, accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetAccountByIDForUpdateRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetAccountByIDForUpdateRow{},
			fmt.Errorf("get account: %w", err)
	}

	return row, nil
}

// lockAdminTarget начинает изменение или удаление учётки с новым снимком для каждого запроса.
func lockAdminTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
) (sqlcgen.GetAccountByIDForUpdateRow, error) {
	if err := q.SetAdminMutationIsolation(ctx); err != nil {
		return sqlcgen.GetAccountByIDForUpdateRow{}, fmt.Errorf(
			"set admin mutation isolation: %w",
			err,
		)
	}

	if _, err := q.LockAccount(ctx, accID); err != nil {
		return sqlcgen.GetAccountByIDForUpdateRow{}, fmt.Errorf(
			"lock account: %w",
			err,
		)
	}

	return accountForUpdate(ctx, q, accID)
}

// readAccountForUpdate блокирует учётку, читает её состояние и проверяет
// If-Match: ревизия не совпала — *models.VersionConflictError.
func readAccountForUpdate(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
	expected int64,
) (sqlcgen.GetAccountByIDForUpdateRow, int64, error) {
	row, err := lockAdminTarget(ctx, q, accID)
	if err != nil {
		return sqlcgen.GetAccountByIDForUpdateRow{}, 0, err
	}

	// Ревизия читается под блокировкой учётки.
	rev, err := q.GetAccountRevision(ctx, accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetAccountByIDForUpdateRow{}, 0, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetAccountByIDForUpdateRow{}, 0,
			fmt.Errorf("get account revision: %w", err)
	}

	if rev != expected {
		return sqlcgen.GetAccountByIDForUpdateRow{}, 0,
			&models.VersionConflictError{Current: rev}
	}

	return row, rev, nil
}

// selfModification — админ меняет роль или флаг disabled собственной
// учётки.
func selfModification(
	actorID, accountID uuid.UUID,
	row sqlcgen.GetAccountByIDForUpdateRow,
	p AdminUpdate,
) bool {
	return actorID == accountID &&
		(p.Role != row.Role || (p.Disabled && !row.Disabled))
}

// checkAccountImmutable проверяет неизменность ldap-учётки, включая группы,
// назначаемые только сопоставлением с AD, и возвращает
// признак понижения включённого local-admin.
func checkAccountImmutable(
	row sqlcgen.GetAccountByIDForUpdateRow,
	p AdminUpdate,
	perms []string,
	oldGroups []sqlcgen.ListAccountGroupsRow,
) (bool, error) {
	if row.Source != sourceLocal {
		immutable := p.DisplayName != row.DisplayName ||
			p.Email != row.Email || p.Role != row.Role ||
			!sameStrings(perms, row.Permissions) ||
			!sameGroupSets(p.GroupIDs, oldGroups)

		if immutable {
			return false, ErrLdapImmutable
		}

		return false, nil
	}

	demotes := row.Role == RoleAdmin && !row.Disabled &&
		(p.Role != RoleAdmin || p.Disabled)

	return demotes, nil
}

// applyAdminUpdate применяет изменение: блокировка админов при понижении,
// обновление учётки, замена групп (только local), пересчёт включённых
// local-admin — ноль после изменения: ErrLastLocalAdmin и откат.
func applyAdminUpdate(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
	rev int64,
	row sqlcgen.GetAccountByIDForUpdateRow,
	p AdminUpdate,
	perms []string,
	demotes bool,
	oldGroups []sqlcgen.ListAccountGroupsRow,
) (groups []sqlcgen.ListAccountGroupsRow, err error) {
	if demotes {
		if err = q.LockEnabledLocalAdmins(ctx); err != nil {
			return nil, fmt.Errorf("lock enabled local admins: %w", err)
		}
	}

	if _, err = q.UpdateAccountByAdmin(
		ctx,
		sqlcgen.UpdateAccountByAdminParams{
			ID: accID, DisplayName: p.DisplayName, Email: p.Email,
			Role: p.Role, Permissions: perms, Disabled: p.Disabled,
			Revision: rev,
		},
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &models.VersionConflictError{Current: rev}
		}

		return nil, fmt.Errorf("update account: %w", err)
	}

	if row.Source == sourceLocal {
		if rerr := replaceGroups(ctx, q, accID, p.GroupIDs); rerr != nil {
			return nil, rerr
		}

		if groups, err = q.ListAccountGroups(ctx, accID); err != nil {
			return nil, fmt.Errorf("list account groups: %w", err)
		}
	} else {
		groups = oldGroups
	}

	if demotes {
		var n int64

		if n, err = q.CountEnabledLocalAdmins(ctx); err != nil {
			return nil, fmt.Errorf("count enabled local admins: %w", err)
		}

		if n == 0 {
			// Откат транзакции: включённых local-admin не осталось.
			return nil, ErrLastLocalAdmin
		}
	}

	return groups, nil
}

// replaceGroups полностью заменяет группы учётки.
func replaceGroups(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
	groupIDs []uuid.UUID,
) error {
	// Несуществующий ID группы — 422, а не FK-нарушение из БД.
	if err := checkGroupsExist(ctx, q, groupIDs); err != nil {
		return err
	}

	if err := q.DeleteAccountGroups(ctx, accID); err != nil {
		return fmt.Errorf("delete account groups: %w", err)
	}

	for _, gid := range groupIDs {
		err := q.AddAccountGroup(ctx, sqlcgen.AddAccountGroupParams{
			AccountID: accID, GroupID: pgtype.UUID{Bytes: gid, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("add account group: %w", err)
		}
	}

	return nil
}

// finishDelete пересчитывает включённых local-admin после удаления
// охраняемой учётки и пишет аудит; ноль — ErrLastLocalAdmin и откат.
func finishDelete(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.GetAccountByIDForUpdateRow,
	protected bool,
	publicLinks int,
) error {
	if protected {
		n, err := q.CountEnabledLocalAdmins(ctx)
		if err != nil {
			return fmt.Errorf("count enabled local admins: %w", err)
		}

		if n == 0 {
			return ErrLastLocalAdmin
		}
	}

	// Логин сохраняется в аудите текстом: внешнего ключа нет.
	return audit.Write(ctx, q, audit.Event{
		Action: "account.delete", ObjectType: objAccount,
		ObjectKey: row.Login, Result: audit.ResultSuccess,
		Details: map[string]any{
			"login": row.Login, "source": row.Source, keyRole: row.Role,
			keyPublicLinks: publicLinks,
		},
	})
}

// writeUpdateAudit пишет событие account.update с дифом изменяемых полей
// и количествами отозванного (revoked, может быть nil).
func writeUpdateAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	login string,
	row sqlcgen.GetAccountByIDForUpdateRow,
	oldGroups []sqlcgen.ListAccountGroupsRow,
	p AdminUpdate,
	perms []string,
	revoked map[string]any,
) error {
	details, err := audit.Diff(
		accDiff{
			DisplayName: row.DisplayName, Email: row.Email, Role: row.Role,
			Permissions: nonEmpty(row.Permissions),
			Groups:      groupIDs(oldGroups), Disabled: row.Disabled,
		},
		accDiff{
			DisplayName: p.DisplayName, Email: p.Email, Role: p.Role,
			Permissions: perms, Groups: uuids(p.GroupIDs),
			Disabled: p.Disabled,
		},
		"display_name", "email", keyRole, "permissions", "groups", "disabled",
	)
	if err != nil {
		return err
	}

	// Ключи "sessions"/"api_tokens"/"link_codes"/"public_links" — рядом
	// с дифом, как в password.change/reset.
	maps.Copy(details, revoked)

	return audit.Write(ctx, q, audit.Event{
		Action: "account.update", ObjectType: objAccount,
		ObjectKey: login, Result: audit.ResultSuccess, Details: details,
	})
}

// revokeForUpdate отзывает выданные учётке доступы при её отключении
// (disabled false→true) или потере эффективного publish_reports:
// отключение — сессии, API-токены, коды привязки и публичные ссылки;
// потеря полномочия у включённой учётки — только ссылки, ровно один отзыв
// (при отключении с потерей полномочия второго не нужно). Возвращает
// количества отозванного для деталей события аудита; отзывать нечего —
// пустая карта, в детали ничего не попадёт.
func (a *Admin) revokeForUpdate(
	ctx context.Context,
	q *sqlcgen.Queries,
	accountID uuid.UUID,
	row sqlcgen.GetAccountByIDForUpdateRow,
	p AdminUpdate,
	perms []string,
) (map[string]any, error) {
	revoked := map[string]any{}

	disabled := !row.Disabled && p.Disabled
	lostPublish := lostPublishReports(row.Role, row.Permissions, p.Role, perms)

	if !disabled && !lostPublish {
		return revoked, nil
	}

	if disabled {
		s, t, c, err := a.revoker.RevokeAccountCredentials(ctx, q, accountID)
		if err != nil {
			return nil, err
		}

		revoked[keySessions], revoked[keyAPITokens], revoked[keyLinkCodes] = s, t, c
	}

	n, err := a.revoker.RevokePublicLinks(ctx, q, accountID)
	if err != nil {
		return nil, fmt.Errorf("revoke public links: %w", err)
	}

	revoked[keyPublicLinks] = n

	return revoked, nil
}

// lostPublishReports — учётка теряет эффективное полномочие публикации
// : сравнение EffectivePermissions до и после изменения. Для ldap-учётки
// EffectivePermissions игнорирует stored при не-editor.
func lostPublishReports(
	oldRole string, oldStored []string,
	newRole string, newStored []string,
) bool {
	had := slices.Contains(
		EffectivePermissions(oldRole, oldStored), string(PermPublishReports),
	)

	has := slices.Contains(
		EffectivePermissions(newRole, newStored), string(PermPublishReports),
	)

	return had && !has
}

// snapshot переводит строку чтения учётки и её группы в снимок ответа.
func (a *Admin) snapshot(
	row sqlcgen.GetAccountByIDRow,
	groups []sqlcgen.ListAccountGroupsRow,
) AdminAccount {
	return AdminAccount{
		ID: uuid.UUID(row.ID.Bytes), Login: row.Login,
		DisplayName: row.DisplayName, Email: row.Email, Source: row.Source,
		Role: row.Role, Permissions: nonEmpty(row.Permissions),
		Disabled: row.Disabled, Locked: locked(row.LockedUntil, a.now()),
		MustChangePassword: row.MustChangePassword,
		TelegramLinked:     row.TelegramLinked,
		LastLoginAt:        tsTime(row.LastLoginAt),
		CreatedAt:          tsTime(row.CreatedAt),
		Groups:             toAccountGroups(groups), Revision: row.Revision,
	}
}

// unknownRoleErr — 422 validation_failed по единственному полю role.
func unknownRoleErr(role string) *ValidationError {
	return invalidFieldErrWithResponse(
		"invalid role",
		keyRole,
		"unknown",
		fmt.Sprintf("unknown role %q", role),
	)
}

// knownRole — роль входит в матрицу ролей.
func knownRole(role string) bool {
	switch role {
	case RoleAdmin, RoleEditor, RoleViewer:
		return true
	default:
		return false
	}
}

// sameStrings сравнивает наборы строк без учёта nil и пустого среза.
func sameStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}

	return slices.Equal(a, b)
}

// sameGroupSets — совпадает ли запрошенный набор групп с текущим у учётки
// (порядок не важен); для ldap-учётки это условие неизменности групп.
func sameGroupSets(ids []uuid.UUID, rows []sqlcgen.ListAccountGroupsRow) bool {
	if len(ids) != len(rows) {
		return false
	}

	cur := make([]string, 0, len(rows))
	for _, r := range rows {
		cur = append(cur, uuid.UUID(r.ID.Bytes).String())
	}

	req := make([]string, 0, len(ids))
	for _, id := range ids {
		req = append(req, id.String())
	}

	slices.Sort(cur)
	slices.Sort(req)

	return slices.Equal(cur, req)
}

// nonEmpty заменяет nil-срез полномочий на пустой: NULL и [] в дифе аудита
// не различаются.
func nonEmpty(s []string) []string {
	if len(s) == 0 {
		return []string{}
	}

	return s
}

// uuids — ID групп строками для дифа аудита.
func uuids(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))

	for _, id := range ids {
		out = append(out, id.String())
	}

	return out
}

// groupIDs — ID групп учётки строками для дифа аудита.
func groupIDs(rows []sqlcgen.ListAccountGroupsRow) []string {
	out := make([]string, 0, len(rows))

	for _, r := range rows {
		out = append(out, uuid.UUID(r.ID.Bytes).String())
	}

	return out
}

// toAccountGroups — группы учётки для снимка ответа.
func toAccountGroups(rows []sqlcgen.ListAccountGroupsRow) []AccountGroup {
	out := make([]AccountGroup, 0, len(rows))

	for _, r := range rows {
		out = append(out, AccountGroup{
			ID: uuid.UUID(r.ID.Bytes), Name: r.Name,
		})
	}

	return out
}

// locked — действует ли на момент now временная блокировка входа;
// она инвариант local-admin не отменяет.
func locked(until pgtype.Timestamptz, now time.Time) bool {
	return until.Valid && until.Time.After(now)
}

// tsTime — nullable timestamptz как time.Time (нулевое при NULL).
func tsTime(t pgtype.Timestamptz) time.Time {
	if t.Valid {
		return t.Time
	}

	return time.Time{}
}
