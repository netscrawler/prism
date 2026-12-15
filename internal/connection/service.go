package connection

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Service читает подключения и их связи с отчётами.
type Service struct {
	source *Source
	pool   TxPool
	usage  UsageFinderFactory
}

// TxPool выполняет запросы и открывает транзакции.
type TxPool interface {
	sqlcgen.DBTX
	db.TxBeginner
}

// UsageFinderFactory связывает поиск зависимостей с переданными запросами.
type UsageFinderFactory func(*sqlcgen.Queries) UsageFinder

// Detail содержит свойства для показа и признаки наличия секретов по путям полей.
type Detail struct {
	ID         uuid.UUID
	Kind       Kind
	Name       string
	Source     Mode
	Revision   int64
	UpdatedAt  pgtype.Timestamptz
	UpdatedBy  Actor
	Properties map[string]any
	Secrets    map[string]bool
	Usage      []Usage
	RunIDs     []uuid.UUID
}

func NewService(
	source *Source,
	pool TxPool,
	usage UsageFinderFactory,
) *Service {
	return &Service{source: source, pool: pool, usage: usage}
}

// Get возвращает подключение по идентификатору и текущие места использования.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Detail, error) {
	entry, err := s.source.entryByID(ctx, id)
	if err != nil {
		return Detail{}, err
	}

	q := sqlcgen.New(s.pool)
	finder := s.usage(q)

	usage, err := finder.Find(ctx, entry.Kind, entry.Name)
	if err != nil {
		return Detail{}, fmt.Errorf("find connection usage: %w", err)
	}

	runs, err := runsUsingConnection(ctx, q, entry.ID)
	if err != nil {
		return Detail{}, err
	}

	detail := connectionDetail(entry, usage)

	detail.ID = id
	detail.RunIDs = runs

	return detail, nil
}

func runsUsingConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) ([]uuid.UUID, error) {
	rows, err := q.ListRunsUsingConnection(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("find runs using connection: %w", err)
	}

	runs := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		runs[i] = uuid.UUID(row.Bytes)
	}

	return runs, nil
}

func connectionDetail(entry Entry, usage []Usage) Detail {
	fields := make(map[string]string)
	properties := splitConfig(reflect.ValueOf(entry.Config), "", fields)
	redactConfigProperties(entry.Config, properties)

	schema, _ := entry.Kind.Schema()
	secrets := make(map[string]bool)
	setSecretPresence(schema, "", fields, secrets)

	return Detail{
		ID:         uuid.UUID(entry.ID.Bytes),
		Kind:       entry.Kind,
		Name:       entry.Name,
		Source:     DBMode,
		Revision:   entry.Revision,
		UpdatedAt:  entry.UpdatedAt,
		UpdatedBy:  entry.UpdatedBy,
		Properties: properties,
		Secrets:    secrets,
		Usage:      usage,
	}
}

func (s *Source) entryByID(ctx context.Context, id uuid.UUID) (Entry, error) {
	row, err := s.store.q.GetConnectionByID(
		ctx,
		pgtype.UUID{Bytes: id, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}

	if err != nil {
		return Entry{}, fmt.Errorf("get connection %s: %w", id, err)
	}

	return s.store.decodeEntry(row)
}

func setSecretPresence(
	schema Schema,
	prefix string,
	fields map[string]string,
	presence map[string]bool,
) {
	for name, property := range schema.Properties {
		path := prefix + name
		if property.Secret {
			_, presence[path] = fields[path]
		}

		setSecretPresence(property, path+".", fields, presence)
	}
}
