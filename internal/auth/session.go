package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Константы ниже задают срок жизни и число пользовательских сессий.
const (
	// CookieName — имя cookie серверной сессии.
	CookieName = "prism_session"
	// IdleTimeout — срок бездействия сессии.
	IdleTimeout = 8 * time.Hour
	// AbsoluteTimeout — максимальный срок жизни сессии.
	AbsoluteTimeout = 7 * 24 * time.Hour

	// maxSessions — максимальное число сессий одной учётной записи.
	maxSessions = 20
	// maxUserAgent — максимальная длина сохраняемого User-Agent в байтах.
	maxUserAgent = 512
	// tokenByteSize — число случайных байтов токена.
	tokenByteSize = 32
)

// newToken — генерирует криптографически случайный токен.
func newToken() (string, error) {
	b := make([]byte, tokenByteSize)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken — sha256 без соли достаточен: токен случайный, 256 бит.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))

	return h[:]
}

// SessionDB — пул: транзакции для Create, запросы без транзакции для Authenticate.
type SessionDB interface {
	sqlcgen.DBTX
	// Begin открывает транзакцию для операций с сессией.
	Begin(context.Context) (pgx.Tx, error)
}

// Sessions создаёт серверные сессии.
type Sessions struct {
	// pool — доступ к базе данных.
	pool SessionDB
	// now — источник текущего времени.
	now func() time.Time
}

// NewSessions — создаёт сервис серверных сессий.
func NewSessions(pool SessionDB) *Sessions {
	return &Sessions{pool: pool, now: time.Now}
}

// Create открывает сессию в одной транзакции под блокировкой учётки. presented —
// токен из присланной cookie: его сессия той же учётки заменяется новой.
// Возвращает открытый токен (только для cookie) и CSRF-токен.
func (s *Sessions) Create(
	ctx context.Context,
	acc Account,
	presented string,
	ip netip.Addr,
	userAgent string,
) (string, string, error) {
	token, err := newToken()
	if err != nil {
		return "", "", err
	}

	csrf, err := newToken()
	if err != nil {
		return "", "", err
	}

	// Обрезка по байтам может разорвать руну — битый хвост отбрасываем.
	if len(userAgent) > maxUserAgent {
		userAgent = strings.ToValidUTF8(userAgent[:maxUserAgent], "")
	}

	now := s.now()
	accID := pgtype.UUID{Bytes: acc.ID, Valid: true}
	ts := func(t time.Time) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: t, Valid: true}
	}

	if err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := s.lockCredentialAccount(ctx, q, accID); err != nil {
			return err
		}

		if presented != "" {
			if err := q.DeleteSessionByTokenForAccount(
				ctx,
				sqlcgen.DeleteSessionByTokenForAccountParams{
					TokenHash: HashToken(presented), AccountID: accID,
				},
			); err != nil {
				return fmt.Errorf("delete presented session: %w", err)
			}
		}

		if err := q.DeleteExpiredSessions(
			ctx,
			sqlcgen.DeleteExpiredSessionsParams{
				AccountID:     accID,
				IdleBefore:    ts(now.Add(-IdleTimeout)),
				CreatedBefore: ts(now.Add(-AbsoluteTimeout)),
			},
		); err != nil {
			return fmt.Errorf("delete expired sessions: %w", err)
		}

		n, err := q.CountSessions(ctx, accID)
		if err != nil {
			return fmt.Errorf("count sessions: %w", err)
		}

		actx := audit.WithActor(ctx, audit.Actor{
			ID: acc.ID, Login: acc.Login, IP: ip, Method: audit.MethodSession,
		})

		for ; n >= maxSessions; n-- {
			old, err := q.DeleteOldestSession(ctx, accID)
			if err != nil {
				return fmt.Errorf("delete oldest session: %w", err)
			}

			if err := audit.Write(actx, q, audit.Event{
				Action: "session.evict", ObjectType: "session",
				ObjectKey: uuid.UUID(old.Bytes).String(),
				Result:    audit.ResultSuccess,
				Details:   map[string]any{keyReason: "session_limit"},
			}); err != nil {
				return err
			}
		}

		p := sqlcgen.CreateSessionParams{
			ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, AccountID: accID,
			TokenHash: HashToken(token), CsrfToken: csrf,
			CreatedAt: ts(now), LastRequestAt: ts(now), UserAgent: userAgent,
		}
		if ip.IsValid() {
			p.Ip = &ip
		}

		if err := q.CreateSession(ctx, p); err != nil {
			return fmt.Errorf("create session: %w", err)
		}

		return nil
	}); err != nil {
		return "", "", err
	}

	return token, csrf, nil
}

// lockCredentialAccount сериализует выпуск сессий и токенов с отзывом доступа.
func (s *Sessions) lockCredentialAccount(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) error {
	row, err := q.LockAccountForCredential(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidCredentials
	}

	if err != nil {
		return fmt.Errorf("lock account: %w", err)
	}

	return credentialAccountStatus(
		s.now(),
		row.Source,
		row.Role,
		row.Disabled,
		row.AdDenied,
		row.AdCheckedAt,
	)
}

// Delete удаляет сессию учётки и пишет аудит action в одной транзакции.
// false — сессии нет или она чужая (аудит не пишется). Актор берётся из ctx.
func (s *Sessions) Delete(
	ctx context.Context,
	accountID, sessionID uuid.UUID,
	action string,
) (bool, error) {
	var deleted bool

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		n, err := q.DeleteSession(ctx, sqlcgen.DeleteSessionParams{
			ID:        pgtype.UUID{Bytes: sessionID, Valid: true},
			AccountID: pgtype.UUID{Bytes: accountID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("delete session: %w", err)
		}

		if deleted = n == 1; !deleted {
			return nil
		}

		return audit.Write(ctx, q, audit.Event{
			Action: action, ObjectType: "session",
			ObjectKey: sessionID.String(), Result: audit.ResultSuccess,
		})
	})

	return deleted && err == nil, err
}

// List — сессии учётки, последние по активности первыми.
func (s *Sessions) List(
	ctx context.Context,
	accountID uuid.UUID,
) ([]sqlcgen.ListSessionsRow, error) {
	rows, err := sqlcgen.New(s.pool).ListSessions(
		ctx, pgtype.UUID{Bytes: accountID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	return rows, nil
}

// SessionProfile содержит данные профиля, дополняющие сведения сессии.
type SessionProfile struct {
	Groups    []sqlcgen.ListSessionGroupsRow
	Recipient PersonalRecipient
}

// Profile читает группы и назначения одной учётки.
func (s *Sessions) Profile(
	ctx context.Context,
	accountID uuid.UUID,
) (SessionProfile, error) {
	q := sqlcgen.New(s.pool)
	id := pgtype.UUID{Bytes: accountID, Valid: true}

	groups, err := q.ListSessionGroups(ctx, id)
	if err != nil {
		return SessionProfile{}, fmt.Errorf("list account groups: %w", err)
	}

	recipient, err := ReadPersonalRecipient(ctx, q, id)

	return SessionProfile{Groups: groups, Recipient: recipient}, err
}
