package auth

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/metrics"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Константы ниже задают проверку входа и блокировку учётной записи.
const (
	// maxFailedLogins — число ошибок входа до временной блокировки.
	maxFailedLogins = 5
	// lockDuration — срок временной блокировки входа.
	lockDuration = 15 * time.Minute

	// minLoginLen — минимальная длина логина.
	minLoginLen = 3
	// maxLoginLen — максимальная длина логина.
	maxLoginLen = 64
	// reasonNoRole — причина отказа при отсутствии назначенной роли.
	reasonNoRole = "no_role"
)

// ErrInvalidCredentials одинакова для всех причин отказа: наружу причина не раскрывается.
var (
	// ErrInvalidCredentials — ошибка неверного логина или пароля.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrNoRole — ошибка отсутствия назначенной роли.
	ErrNoRole = errors.New("no ldap role")
	// ErrLDAPUnavailable — ошибка недоступного LDAP-каталога.
	ErrLDAPUnavailable = errors.New("ldap unavailable")
)

// Account — результат успешного входа.
type Account struct {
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
	// MustChangePassword — признак обязательной смены пароля.
	MustChangePassword bool
	// TelegramLinked — признак привязки Telegram к учётке.
	TelegramLinked bool
}

// NormalizeLogin приводит введённый логин к виду, в котором он хранится.
func NormalizeLogin(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// ValidLogin проверяет уже нормализованный логин: 3–64 символа [a-z0-9._-].
func ValidLogin(s string) bool {
	if len(s) < minLoginLen || len(s) > maxLoginLen {
		return false
	}

	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') &&
			r != '.' && r != '_' && r != '-' {
			return false
		}
	}

	return true
}

// Login проверяет локальные учётные данные со счётчиком неудач и блокировкой.
type Login struct {
	// pool — доступ к базе данных.
	pool interface {
		// Begin открывает транзакцию для проверки учётных данных.
		Begin(context.Context) (pgx.Tx, error)
	}
	// now задаёт время для проверки блокировки и обновления попыток входа.
	now func() time.Time
	// directory выполняет проверку учётных данных через LDAP.
	directory ldap.Directory
	// revoker отзывает доступ при потере LDAP-роли.
	revoker Revoker
}

// NewLogin — создаёт сервис проверки учётных данных.
func NewLogin(pool interface {
	// Begin открывает транзакцию для проверки учётных данных.
	Begin(context.Context) (pgx.Tx, error)
},
) *Login {
	l := &Login{pool: pool, now: time.Now}

	l.revoker = NewCredentialRevoker(func() time.Time { return l.now() })

	return l
}

// SetDirectory включает LDAP-ветку входа при наличии секции конфига.
func (l *Login) SetDirectory(
	directory ldap.Directory,
) {
	l.directory = directory
}

// Check проверяет вход и пишет аудит в той же транзакции. При отказе транзакция
// коммитится (счётчик и аудит сохраняются), результат — ErrInvalidCredentials.
func (l *Login) Check(
	ctx context.Context,
	login, password string,
	ip netip.Addr,
) (Account, error) {
	login = NormalizeLogin(login)

	var (
		acc    Account
		reason string
		source string
	)

	err := store.ExecTx(ctx, l.pool, func(q *sqlcgen.Queries) error {
		var err error

		acc, reason, err = l.attempt(ctx, q, login, password, &source)
		if err != nil {
			return err
		}

		ev := audit.Event{
			Action: "auth.login", ObjectType: "account", ObjectKey: login,
			Result: audit.ResultSuccess,
		}
		if reason != "" {
			ev.Result = audit.ResultDenied
			ev.Details = map[string]any{keyReason: reason}
		}

		actx := audit.WithActor(ctx, audit.Actor{
			ID: acc.ID, Login: login, IP: ip, Method: audit.MethodSession,
		})

		return audit.Write(actx, q, ev)
	})
	if source != "" {
		result := audit.ResultSuccess
		switch {
		case err != nil:
			result = audit.ResultFailed
		case reason != "":
			result = audit.ResultDenied
		}

		metrics.LoginAttempts.WithLabelValues(source, string(result)).Inc()
	}

	if err != nil {
		return Account{}, err
	}

	// Пароль AD верен, но до сопоставления ролей доступ в ЛК закрыт.
	if reason == reasonNoRole {
		return Account{}, ErrNoRole
	}

	if reason != "" {
		return Account{}, ErrInvalidCredentials
	}

	return acc, nil
}

// attempt возвращает непустую reason при отказе; acc.ID заполнен, если учётка найдена.
// attempt выбирает локальную или смешанную проверку в одной транзакции.
func (l *Login) attempt(
	ctx context.Context,
	q *sqlcgen.Queries,
	login, password string,
	source *string,
) (acc Account, reason string, err error) {
	if l.directory != nil {
		*source = sourceLDAP

		return l.attemptLDAPOrLocal(ctx, q, login, password, source)
	}

	*source = sourceLocal

	return l.attemptLocal(ctx, q, login, password)
}

// attemptLocal сохраняет прежние счётчик неудач и блокировку локального пароля.
func (l *Login) attemptLocal(
	ctx context.Context,
	q *sqlcgen.Queries,
	login, password string,
) (acc Account, reason string, err error) {
	deny := func(r string) (Account, string, error) {
		CheckDummy(password)

		return acc, r, nil
	}

	if !ValidLogin(login) {
		return deny("unknown_login")
	}

	row, err := q.GetAccountByLoginForUpdate(ctx, login)
	if errors.Is(err, pgx.ErrNoRows) {
		return deny("unknown_login")
	}

	if err != nil {
		return acc, "", fmt.Errorf("get account: %w", err)
	}

	acc = Account{
		ID: row.ID.Bytes, Login: row.Login, DisplayName: row.DisplayName,
		Email: row.Email, Source: row.Source, Role: row.Role,
		Permissions:        row.Permissions,
		MustChangePassword: row.MustChangePassword,
		TelegramLinked:     row.TelegramLinked,
	}

	now := l.now()

	switch {
	case row.Source != "local" || row.PasswordHash == nil:
		return deny("not_local")
	case row.Disabled:
		return deny(reasonDisabled)
	case row.LockedUntil.Valid && row.LockedUntil.Time.After(now):
		// Попытки во время блокировки её не продлевают.
		return deny("locked")
	}

	failed := row.FailedLogins
	if row.LockedUntil.Valid { // блокировка истекла — счётчик устарел
		failed = 0
	}

	if CheckPassword(*row.PasswordHash, password) {
		if err := q.RecordLoginSuccess(ctx, sqlcgen.RecordLoginSuccessParams{
			ID:          row.ID,
			LastLoginAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return Account{}, "", fmt.Errorf("record login success: %w", err)
		}

		return acc, "", nil
	}

	p := sqlcgen.RecordLoginFailureParams{ID: row.ID, FailedLogins: failed + 1}
	if p.FailedLogins >= maxFailedLogins {
		p.FailedLogins = 0
		p.LockedUntil = pgtype.Timestamptz{
			Time: now.Add(lockDuration), Valid: true,
		}
	}

	if err := q.RecordLoginFailure(ctx, p); err != nil {
		return Account{}, "", fmt.Errorf("record login failure: %w", err)
	}

	return acc, "bad_password", nil
}
