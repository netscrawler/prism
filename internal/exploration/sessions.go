// Package exploration управляет временными данными личных исследований.
package exploration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"prism/internal/auth"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrNotFound = errors.New("exploration session not found")
	ErrLimit    = errors.New("exploration session limit reached")
)

// Sessions хранит сессии процесса независимо от входов в кабинет.
type Sessions struct {
	limits  func(context.Context, uuid.UUID) (auth.EffectiveLimits, error)
	idle    time.Duration
	log     *slog.Logger
	mu      sync.Mutex
	active  map[uuid.UUID]*session
	running map[uuid.UUID]int64
}

type session struct {
	owner   uuid.UUID
	db      *duck.Session
	dir     string
	expires time.Time
	timer   *time.Timer
	busy    chan struct{}
	sources []pgtype.UUID
}

// NewSessions задаёт источник лимитов и срок бездействия.
func NewSessions(
	limits func(context.Context, uuid.UUID) (auth.EffectiveLimits, error),
	idle time.Duration,
	log *slog.Logger,
) *Sessions {
	return &Sessions{
		limits:  limits,
		idle:    idle,
		log:     log,
		active:  make(map[uuid.UUID]*session),
		running: make(map[uuid.UUID]int64),
	}
}

// Create открывает отдельную DuckDB с лимитами владельца.
func (m *Sessions) Create(
	ctx context.Context,
	owner uuid.UUID,
) (uuid.UUID, error) {
	limits, err := m.limits(ctx, owner)
	if err != nil {
		return uuid.Nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return uuid.Nil, os.ErrClosed
	}

	var count int64

	for id, s := range m.active {
		if s.owner == owner && !m.expire(id) {
			count++
		}
	}

	if count >= limits.Sessions {
		return uuid.Nil, ErrLimit
	}

	dir, err := os.MkdirTemp("", "prism-exploration-")
	if err != nil {
		return uuid.Nil, err
	}

	db, err := duck.NewSession(
		ctx,
		dir,
		duck.Config{
			Threads:     1,
			MemoryLimit: fmt.Sprintf("%dB", limits.MemoryBytes),
		},
	)
	if err != nil {
		return uuid.Nil, errors.Join(err, os.RemoveAll(dir))
	}

	err = db.Exec(
		ctx,
		"SET max_temp_directory_size = ?",
		fmt.Sprintf("%dB", limits.TempBytes),
	)
	if err == nil {
		err = db.Exec(ctx, "SET lock_configuration = true")
	}

	if err != nil {
		return uuid.Nil, errors.Join(err, db.Close(), os.RemoveAll(dir))
	}

	id := uuid.New()
	s := &session{
		owner:   owner,
		db:      db,
		dir:     dir,
		expires: time.Now().Add(m.idle),
	}

	m.active[id] = s
	s.timer = time.AfterFunc(m.idle, func() {
		m.mu.Lock()
		defer m.mu.Unlock()

		m.expire(id)
	})

	return id, nil
}

func (m *Sessions) expire(id uuid.UUID) bool {
	s := m.active[id]
	if s == nil {
		return true
	}

	if s.busy != nil || time.Now().Before(s.expires) {
		return false
	}

	if err := m.remove(id); err != nil {
		m.log.Error("clean up exploration session", "error", err)
	}

	return true
}

func (m *Sessions) remove(id uuid.UUID) error {
	s := m.active[id]
	delete(m.active, id)

	return s.close()
}

func (s *session) close() error {
	s.timer.Stop()

	return errors.Join(s.db.Close(), os.RemoveAll(s.dir))
}

// Пока ждём завершения операции, сессию могут удалить. Проверяем её заново под m.mu.
func (m *Sessions) lookup(
	ctx context.Context,
	owner, id uuid.UUID,
) (*session, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		s := m.active[id]
		if s == nil || s.owner != owner || m.expire(id) {
			return nil, ErrNotFound
		}

		done := s.busy
		if done == nil {
			return s, nil
		}

		m.mu.Unlock()

		select {
		case <-ctx.Done():
		case <-done:
		}

		m.mu.Lock()
	}
}

// Use выполняет работу последовательно внутри одной сессии.
// Соединение и каталог нельзя использовать после возврата из fn.
func (m *Sessions) Use(
	owner, id uuid.UUID,
	fn func(*duck.Session, string) error,
) error {
	return m.use(
		context.Background(),
		owner,
		id,
		0,
		func(s *session) error { return fn(s.db, s.dir) },
	)
}

func (m *Sessions) use(
	ctx context.Context,
	owner, id uuid.UUID,
	parallel int64,
	fn func(*session) error,
) error {
	m.mu.Lock()

	s, err := m.lookup(ctx, owner, id)
	if err != nil {
		m.mu.Unlock()

		return err
	}

	if parallel > 0 {
		if m.running[owner] >= parallel {
			m.mu.Unlock()

			return ErrLimit
		}

		m.running[owner]++
	}

	s.busy = make(chan struct{})
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()

		if parallel > 0 {
			m.running[owner]--
			if m.running[owner] == 0 {
				delete(m.running, owner)
			}
		}

		s.expires = time.Now().Add(m.idle)
		s.timer.Reset(m.idle)
		close(s.busy)

		s.busy = nil
	}()

	return fn(s)
}

// Resume продлевает срок жизни личной сессии.
func (m *Sessions) Resume(owner, id uuid.UUID) error {
	return m.Use(owner, id, func(*duck.Session, string) error { return nil })
}

// End удаляет временные данные владельца.
func (m *Sessions) End(owner, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.lookup(context.Background(), owner, id); err != nil {
		return err
	}

	return m.remove(id)
}

// Close запрещает создание новых сессий и освобождает оставшиеся ресурсы.
func (m *Sessions) Close() error {
	m.mu.Lock()

	active := m.active

	m.active = nil
	m.mu.Unlock()

	var err error

	for _, s := range active {
		m.mu.Lock()

		done := s.busy
		m.mu.Unlock()

		if done != nil {
			<-done
		}

		err = errors.Join(err, s.close())
	}

	return err
}
