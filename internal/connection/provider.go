package connection

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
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

	// Source выбирает один источник подключений при создании.
	Source struct {
		config configProvider
		db     *dbProvider
	}

	connectionKey struct {
		kind Kind
		name string
	}

	configProvider map[connectionKey]Entry

	dbProvider struct {
		store *Store
		mu    sync.Mutex
		cache map[connectionKey]*Entry
	}
)

const (
	// DefaultName — имя подключений из одиночных секций конфигурации.
	DefaultName = "default"
	// ConfigMode использует настройки из файла и переменных окружения.
	ConfigMode Mode = "config"
	// DBMode использует настройки из PostgreSQL.
	DBMode Mode = "db"
)

// ErrNotFound означает, что в выбранном источнике нет такого подключения.
var ErrNotFound = errors.New("connection not found")

// NewProvider выбирает источник при старте и проверяет его доступность.
func NewProvider(
	ctx context.Context,
	entries []Entry,
	q *sqlcgen.Queries,
	cipher *secret.Cipher,
	log *slog.Logger,
) (*Source, error) {
	stats, err := q.GetConnectionStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("check connections in database: %w", err)
	}

	if stats.Total == 0 {
		sources, err := newConfigProvider(entries)
		if err != nil {
			return nil, err
		}

		return &Source{config: sources}, nil
	}

	if stats.HasSecrets && cipher == nil {
		return nil, fmt.Errorf(
			"read connections from database: %w",
			ErrNoSecretsKey,
		)
	}

	if len(entries) > 0 {
		log.WarnContext(
			ctx,
			"connection settings from config are ignored in database mode",
		)
	}

	return &Source{db: &dbProvider{
		store: NewStore(q, cipher),
		cache: make(map[connectionKey]*Entry),
	}}, nil
}

// Mode возвращает выбранный при старте источник подключений.
func (s *Source) Mode() Mode {
	if s.db != nil {
		return DBMode
	}

	return ConfigMode
}

// Status возвращает число подключений из выбранного при старте источника.
func (s *Source) Status(ctx context.Context) (Status, error) {
	if s.db == nil {
		return Status{Source: ConfigMode, Count: int64(len(s.config))}, nil
	}

	stats, err := s.db.store.q.GetConnectionStats(ctx)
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

// ListNames возвращает имена и виды подключений активного источника.
func (s *Source) ListNames(ctx context.Context) ([]Name, error) {
	if s.db != nil {
		rows, err := s.db.store.q.ListConnectionNames(ctx)
		if err != nil {
			return nil, fmt.Errorf("list connection names: %w", err)
		}

		names := make([]Name, 0, len(rows))
		for _, row := range rows {
			names = append(names, Name{Name: row.Name, Kind: Kind(row.Kind)})
		}

		return names, nil
	}

	names := make([]Name, 0, len(s.config))
	for key := range s.config {
		names = append(names, Name{Name: key.name, Kind: key.kind})
	}

	slices.SortFunc(names, func(a, b Name) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind))
	})

	return names, nil
}

// HasKind сообщает, есть ли подключение этого вида в активном источнике.
func (s *Source) HasKind(ctx context.Context, kind Kind) (bool, error) {
	if s.db != nil {
		return s.db.store.q.HasConnectionKind(ctx, string(kind))
	}

	for key := range s.config {
		if key.kind == kind {
			return true, nil
		}
	}

	return false, nil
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

// NewStaticProvider отдаёт уже проверенные настройки из памяти.
func NewStaticProvider(entries []Entry) Provider {
	return staticProvider(entries)
}

// Get возвращает настройки по виду и имени из активного источника.
func (s *Source) Get(
	ctx context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	if s.db != nil {
		return s.db.Get(ctx, kind, name)
	}

	return s.config.Get(ctx, kind, name)
}

// ForRun читает выбранный источник подключений в транзакции запуска.
func (s *Source) ForRun(q *sqlcgen.Queries) Provider {
	if s == nil {
		return nil
	}

	if s.db == nil {
		return s.config
	}

	return runProvider{store: NewStore(q, s.db.store.cipher)}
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

func newConfigProvider(entries []Entry) (configProvider, error) {
	provider := staticProvider(entries)

	hasGrafana := func(name string) bool {
		_, ok := provider[connectionKey{kind: Grafana, name: name}]

		return ok
	}

	for _, entry := range entries {
		if err := entry.Kind.Validate(entry.Config, hasGrafana); err != nil {
			return nil, fmt.Errorf(
				"validate %s connection %q: %w",
				entry.Kind,
				entry.Name,
				err,
			)
		}
	}

	return provider, nil
}

func staticProvider(entries []Entry) configProvider {
	provider := make(configProvider, len(entries))
	for _, entry := range entries {
		provider[connectionKey{kind: entry.Kind, name: entry.Name}] = entry
	}

	return provider
}

func (p configProvider) Get(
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

func (p *dbProvider) Get(
	ctx context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	key := connectionKey{kind: kind, name: name}

	p.mu.Lock()

	cached := p.cache[key]
	p.mu.Unlock()

	stamp, err := p.store.q.GetConnectionStamp(
		ctx,
		sqlcgen.GetConnectionStampParams{
			Kind: string(kind),
			Name: name,
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		p.replaceCached(key, cached, nil)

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

	entry, err := p.store.Get(ctx, kind, name)
	if errors.Is(err, pgx.ErrNoRows) {
		p.replaceCached(key, cached, nil)

		return Entry{}, notFound(kind, name)
	}

	if err != nil {
		return Entry{}, err
	}

	p.replaceCached(key, cached, &entry)

	return entry, nil
}

func (p *dbProvider) replaceCached(key connectionKey, previous, next *Entry) {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Не перезаписываем снимок, установленный параллельным чтением.
	if p.cache[key] != previous {
		return
	}

	if next == nil {
		delete(p.cache, key)

		return
	}

	p.cache[key] = next
}

func notFound(kind Kind, name string) error {
	return fmt.Errorf("%w: %s %q", ErrNotFound, kind, name)
}
