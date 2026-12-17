package auth

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/metrics"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// ldapSyncInterval — период повторной проверки действующих учёток.
	ldapSyncInterval = 5 * time.Minute
	// ldapSyncWorkers ограничивает число одновременных запросов к AD.
	ldapSyncWorkers = 32
)

// LDAPSync сверяет действующие LDAP-учётки с каталогом.
type LDAPSync struct {
	// pool — пул запросов и транзакций синхронизации.
	pool SessionDB
	// directory — чтение AD по устойчивому идентификатору.
	directory interface {
		Lookup(uuid.UUID) (ldap.User, error)
	}
	// now — часы синхронизации.
	now func() time.Time
	// revoker отзывает доступ внутри транзакции.
	revoker Revoker
	status  atomic.Pointer[ldapSyncStatus]
}

type ldapSyncStatus struct {
	lastSuccess   time.Time
	lastErrorCode string
}

// NewLDAPSync создаёт задачу фоновой проверки.
func NewLDAPSync(pool SessionDB, directory ldap.Directory) *LDAPSync {
	s := &LDAPSync{pool: pool, directory: directory, now: time.Now}

	s.revoker = NewCredentialRevoker(func() time.Time { return s.now() })

	return s
}

// SyncStatus возвращает время последнего успешного цикла и безопасный код текущей ошибки.
func (s *LDAPSync) SyncStatus() (time.Time, string) {
	if status := s.status.Load(); status != nil {
		return status.lastSuccess, status.lastErrorCode
	}

	return time.Time{}, ""
}

func (s *LDAPSync) recordSyncError(code string) {
	lastSuccess, _ := s.SyncStatus()
	s.status.Store(
		&ldapSyncStatus{lastSuccess: lastSuccess, lastErrorCode: code},
	)
}

// Run проверяет учётки при запуске и затем по таймеру до отмены контекста.
func (s *LDAPSync) Run(ctx context.Context, log *slog.Logger) {
	ticker := time.NewTicker(ldapSyncInterval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		s.runOnce(ctx, log)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runOnce выбирает кандидатов одним снимком и проверяет их без блокировок БД.
func (s *LDAPSync) runOnce(ctx context.Context, log *slog.Logger) {
	now := s.now()

	accounts, err := sqlcgen.New(s.pool).ListLDAPAccountsForSync(
		ctx, sqlcgen.ListLDAPAccountsForSyncParams{
			IdleBefore: pgtype.Timestamptz{
				Time:  now.Add(-IdleTimeout),
				Valid: true,
			},
			CreatedBefore: pgtype.Timestamptz{
				Time:  now.Add(-AbsoluteTimeout),
				Valid: true,
			},
			Now: pgtype.Timestamptz{Time: now, Valid: true},
		},
	)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			s.recordSyncError("database")
			metrics.RecordLDAPSyncErrors(0, 1)
			log.ErrorContext(ctx, "list LDAP accounts for sync")
		}

		return
	}

	var (
		workers                            sync.WaitGroup
		directoryFailures, storageFailures atomic.Int64
		canceled                           atomic.Bool
	)

	// У каждого рабочего свой диапазон кандидатов, новые запросы при отмене не запускаются.
	for worker := range min(ldapSyncWorkers, len(accounts)) {
		workers.Go(func() {
			for i := worker; i < len(accounts) && ctx.Err() == nil; i += ldapSyncWorkers {
				err := s.syncAccount(ctx, accounts[i])
				switch {
				case err == nil:
				case ctx.Err() != nil || errors.Is(err, context.Canceled):
					canceled.Store(true)
				case errors.Is(err, ErrLDAPUnavailable):
					directoryFailures.Add(1)
				default:
					storageFailures.Add(1)
				}
			}
		})
	}

	workers.Wait()

	directoryErrors, databaseErrors := directoryFailures.Load(), storageFailures.Load()
	metrics.RecordLDAPSyncErrors(directoryErrors, databaseErrors)

	if ctx.Err() != nil || canceled.Load() {
		return
	}

	if directoryErrors != 0 || databaseErrors != 0 {
		code := "directory"
		if databaseErrors != 0 {
			code = "database"
		}

		s.recordSyncError(code)
		log.WarnContext(ctx, "LDAP sync completed with errors",
			slog.Int64("directory_errors", directoryErrors),
			slog.Int64("storage_errors", databaseErrors))
	} else if len(accounts) != 0 {
		completed := s.now()
		s.status.Store(&ldapSyncStatus{lastSuccess: completed})
		metrics.RecordLDAPSyncSuccess(completed)
	}
}

// syncAccount принимает результат AD только для исходного снимка прав.
func (s *LDAPSync) syncAccount(
	ctx context.Context,
	candidate sqlcgen.ListLDAPAccountsForSyncRow,
) error {
	user, err := s.directory.Lookup(candidate.ObjectGuid.Bytes)
	checked := s.now()

	var reason string

	switch {
	case errors.Is(err, ldap.ErrNotFound):
		user = ldap.User{}
		reason = "not_found"

	case errors.Is(err, context.Canceled):
		return err

	case err != nil || user.GUID != candidate.ObjectGuid.Bytes:
		return ErrLDAPUnavailable
	case user.Disabled:
		reason = reasonDisabled
	case !user.ExpiresAt.IsZero() && !checked.Before(user.ExpiresAt):
		reason = "expired"
	}

	err = s.commitResult(ctx, candidate, user, checked, reason)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok &&
		pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == "accounts_login_key" {
		// Уникальность могла нарушить учётка, созданная после проверки коллизии.
		user.Login = ""

		return s.commitResult(ctx, candidate, user, checked, reason)
	}

	return err
}

// commitResult записывает результат AD только для исходного снимка прав.
func (s *LDAPSync) commitResult(
	ctx context.Context,
	candidate sqlcgen.ListLDAPAccountsForSyncRow,
	user ldap.User,
	checked time.Time,
	reason string,
) error {
	return store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		revision, err := q.LockLDAPMappingsRevisionForShare(ctx)
		if err != nil {
			return fmt.Errorf("lock LDAP mappings revision: %w", err)
		}

		if revision != candidate.MappingsRevision {
			return nil
		}

		account, err := q.LockLDAPAccountForSync(ctx, candidate.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("lock LDAP account for sync: %w", err)
		}

		if account.Revision != candidate.Revision ||
			account.AdCheckedAt.Valid != candidate.AdCheckedAt.Valid ||
			!account.AdCheckedAt.Time.Equal(candidate.AdCheckedAt.Time) {
			return nil
		}

		return s.applyResult(
			ctx,
			q,
			candidate.ID,
			account,
			user,
			checked,
			reason,
		)
	})
}

// applyResult обновляет права и свежесть только под блокировками учётки и сопоставлений.
func (s *LDAPSync) applyResult(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	account sqlcgen.LockLDAPAccountForSyncRow,
	user ldap.User,
	checked time.Time,
	reason string,
) error {
	var rights ldap.Rights

	groups := user.Groups

	if reason == "" {
		mappings, err := loadLDAPMappings(ctx, q)
		if err != nil {
			return err
		}

		rights = ldap.Compute(groups, mappings)
		if !rights.HasRole {
			reason = reasonNoRole
		}
	}

	if groups == nil {
		groups = []ldap.Group{}
	}

	groupJSON, err := json.Marshal(groups)
	if err != nil {
		return fmt.Errorf("marshal AD groups: %w", err)
	}

	currentGroups, err := q.ListAccountGroups(ctx, id)
	if err != nil {
		return fmt.Errorf("list LDAP account groups: %w", err)
	}

	role, permissions := ldapRole(rights), nonEmpty(rights.Permissions)
	groupsChanged := !sameGroupSets(rights.Groups, currentGroups)
	denied := account.AdDenied || reason != ""

	params := sqlcgen.UpdateLDAPAccountFromSyncParams{
		ID:            id,
		AdGroups:      groupJSON,
		AdCheckedAt:   pgtype.Timestamptz{Time: checked, Valid: true},
		Role:          role,
		Permissions:   permissions,
		AdDenied:      denied,
		GroupsChanged: groupsChanged,
	}
	if user.GUID != uuid.Nil {
		params.DisplayName, params.Email, params.Dn = &user.DisplayName, &user.Email, &user.DN
		if err := setSyncLogin(
			ctx,
			q,
			id,
			account.Login,
			user.Login,
			&params,
		); err != nil {
			return err
		}
	}

	if err := q.UpdateLDAPAccountFromSync(ctx, params); err != nil {
		return fmt.Errorf("update LDAP account from sync: %w", err)
	}

	if groupsChanged {
		if err := replaceGroups(ctx, q, id, rights.Groups); err != nil {
			return err
		}
	}

	newDenial := denied && !account.AdDenied
	if newDenial ||
		lostPublishReports(
			account.Role,
			account.Permissions,
			role,
			permissions,
		) {
		return s.revoke(ctx, q, id.Bytes, newDenial, reason)
	}

	return nil
}

// setSyncLogin обновляет незанятый логин, сохраняя идентификатор учётки и приоритет local.
func setSyncLogin(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	previous, proposed string,
	params *sqlcgen.UpdateLDAPAccountFromSyncParams,
) error {
	login := NormalizeLogin(proposed)
	if login == previous || !validLDAPLogin(login) {
		return nil
	}

	other, err := q.GetAccountByLogin(ctx, login)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check synchronized LDAP login: %w", err)
	}

	if errors.Is(err, pgx.ErrNoRows) || other.ID == id {
		params.Login = &login
	}

	return nil
}

// revoke сохраняет отзыв и аудит системного решения в общей транзакции.
func (s *LDAPSync) revoke(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	denied bool,
	reason string,
) error {
	var sessions, tokens, codes int

	if denied {
		var err error

		sessions, tokens, codes, err = s.revoker.RevokeAccountCredentials(
			ctx,
			q,
			id,
		)
		if err != nil {
			return fmt.Errorf("revoke LDAP credentials: %w", err)
		}
	} else if reason == "" {
		reason = "publish_reports"
	}

	links, err := s.revoker.RevokePublicLinks(ctx, q, id)
	if err != nil {
		return fmt.Errorf("revoke LDAP public links: %w", err)
	}

	ctx = audit.WithActor(ctx, audit.Actor{Method: audit.MethodSystem})

	return audit.Write(ctx, q, audit.Event{
		Action:     "ldap.sync.revoke",
		ObjectType: "account",
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
		Details: map[string]any{
			keyReason: reason, keySessions: sessions, keyAPITokens: tokens,
			keyLinkCodes: codes, "public_links": links,
		},
	})
}
