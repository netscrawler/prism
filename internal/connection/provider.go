package connection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

type (
	// Provider отдаёт снимки для сборщиков. Настройки снимка неизменяемы.
	Provider interface {
		Get(ctx context.Context, kind Kind, name string) (Entry, error)
	}

	// Mode определяет источник настроек подключений.
	Mode string

	// Status содержит активный источник и общее число его подключений.
	Status struct {
		Source Mode  `json:"source"`
		Count  int64 `json:"count"`
	}

	// Source читает и кеширует подключения из PostgreSQL.
	Source struct {
		store *Store
		mu    sync.Mutex
		cache map[connectionKey]*Entry
	}

	connectionKey struct {
		kind Kind
		name string
	}

	memoryProvider map[connectionKey]Entry
)

const (
	// DefaultName — имя подключения, используемое компонентом по умолчанию.
	DefaultName = "default"
	// DBMode использует настройки из PostgreSQL.
	DBMode Mode = "db"
)

// ErrNotFound означает, что подключение не найдено.
var ErrNotFound = errors.New("connection not found")

// NewProvider проверяет доступность хранилища подключений.
func NewProvider(
	ctx context.Context,
	q *sqlcgen.Queries,
	cipher *secret.Cipher,
) (*Source, error) {
	stats, err := q.GetConnectionStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("check connections in database: %w", err)
	}

	if stats.HasSecrets && cipher == nil {
		return nil, fmt.Errorf(
			"read connections from database: %w",
			ErrNoSecretsKey,
		)
	}

	return &Source{
		store: NewStore(q, cipher),
		cache: make(map[connectionKey]*Entry),
	}, nil
}

// Status возвращает число подключений в PostgreSQL.
func (s *Source) Status(ctx context.Context) (Status, error) {
	stats, err := s.store.q.GetConnectionStats(ctx)
	if err != nil {
		return Status{Source: DBMode}, fmt.Errorf("count connections: %w", err)
	}

	return Status{Source: DBMode, Count: stats.Total}, nil
}

// Name содержит только поля подключения, доступные редактору в справочнике.
type Name struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
}

// ListNames возвращает имена и виды подключений.
func (s *Source) ListNames(ctx context.Context) ([]Name, error) {
	rows, err := s.store.q.ListConnectionNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("list connection names: %w", err)
	}

	names := make([]Name, 0, len(rows))
	for _, row := range rows {
		names = append(names, Name{Name: row.Name, Kind: Kind(row.Kind)})
	}

	return names, nil
}

// HasKind сообщает, есть ли подключение этого вида в PostgreSQL.
func (s *Source) HasKind(ctx context.Context, kind Kind) (bool, error) {
	return s.store.q.HasConnectionKind(ctx, string(kind))
}

// GetConfig возвращает типизированные настройки для коллектора.
func GetConfig[T any](
	ctx context.Context,
	provider Provider,
	kind Kind,
	name string,
) (T, error) {
	var zero T

	entry, err := provider.Get(ctx, kind, name)
	if err != nil {
		return zero, err
	}

	cfg, ok := entry.Config.(T)
	if !ok {
		return zero, fmt.Errorf("invalid config type for %s", kind)
	}

	return cfg, nil
}

// AppendEntries добавляет именованные настройки в порядке имён.
func AppendEntries[T any](
	entries []Entry,
	kind Kind,
	configs map[string]T,
) []Entry {
	for _, name := range slices.Sorted(maps.Keys(configs)) {
		entries = append(
			entries,
			Entry{Kind: kind, Name: name, Config: configs[name]},
		)
	}

	return entries
}

// ForRun читает подключения в транзакции запуска.
func (s *Source) ForRun(q *sqlcgen.Queries) Provider {
	if s == nil {
		return nil
	}

	return runProvider{store: NewStore(q, s.store.cipher)}
}

type runProvider struct {
	store *Store
}

func (p runProvider) Get(
	ctx context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	row, err := p.store.q.LockRunConnection(
		ctx,
		sqlcgen.LockRunConnectionParams{
			Kind: string(kind),
			Name: name,
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, notFound(kind, name)
	}

	if err != nil {
		return Entry{}, err
	}

	return p.store.decodeEntry(row)
}

// NewStaticProvider отдаёт уже проверенные настройки из памяти.
func NewStaticProvider(entries []Entry) Provider {
	provider := make(memoryProvider, len(entries))
	for _, entry := range entries {
		provider[connectionKey{kind: entry.Kind, name: entry.Name}] = entry
	}

	return provider
}

func (p memoryProvider) Get(
	_ context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	entry, ok := p[connectionKey{kind: kind, name: name}]
	if !ok {
		return Entry{}, notFound(kind, name)
	}

	return entry, nil
}

// Get возвращает настройки по виду и имени.
func (s *Source) Get(
	ctx context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	key := connectionKey{kind: kind, name: name}

	s.mu.Lock()

	cached := s.cache[key]
	s.mu.Unlock()

	stamp, err := s.store.q.GetConnectionStamp(
		ctx,
		sqlcgen.GetConnectionStampParams{
			Kind: string(kind),
			Name: name,
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		s.replaceCached(key, cached, nil)

		return Entry{}, notFound(kind, name)
	}

	if err != nil {
		return Entry{}, fmt.Errorf(
			"check %s connection revision %q: %w",
			kind,
			name,
			err,
		)
	}

	if cached != nil && cached.ID == stamp.ID &&
		cached.Revision == stamp.Revision {
		return *cached, nil
	}

	entry, err := s.store.Get(ctx, kind, name)
	if errors.Is(err, pgx.ErrNoRows) {
		s.replaceCached(key, cached, nil)

		return Entry{}, notFound(kind, name)
	}

	if err != nil {
		return Entry{}, err
	}

	s.replaceCached(key, cached, &entry)

	return entry, nil
}

func (s *Source) replaceCached(key connectionKey, previous, next *Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Не перезаписываем снимок, установленный параллельным чтением.
	if s.cache[key] != previous {
		return
	}

	if next == nil {
		delete(s.cache, key)

		return
	}

	s.cache[key] = next
}

func notFound(kind Kind, name string) error {
	return fmt.Errorf("%w: %s %q", ErrNotFound, kind, name)
}
