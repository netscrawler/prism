package connection

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Service читает подключения и их связи с отчётами.
type Service struct {
	source      *Source
	pool        TxPool
	usage       UsageFinderFactory
	Credentials CredentialWriter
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
	Postgres       *PostgresDetail
	Mask           int32
	CanManage      bool
	ID             uuid.UUID
	Kind           Kind
	Name           string
	Source         Mode
	Revision       int64
	UpdatedAt      pgtype.Timestamptz
	UpdatedBy      Actor
	Properties     map[string]any
	Secrets        map[string]bool
	Usage          []Usage
	RunIDs         []uuid.UUID
	HTTPCredential *CredentialLink
}

func NewService(
	source *Source,
	pool TxPool,
	usage UsageFinderFactory,
) *Service {
	return &Service{source: source, pool: pool, usage: usage}
}

// Pool предоставляет хранилище для управления правами подключений.
func (s *Service) Pool() TxPool { return s.pool }

func connectionActor(ctx context.Context) pgtype.UUID {
	a, ok := audit.ActorFrom(ctx)

	return pgtype.UUID{Bytes: a.ID, Valid: ok && a.ID != uuid.Nil}
}

// Get возвращает подключение по идентификатору и текущие места использования.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Detail, error) {
	row, err := managedConnection(ctx, s.source.store.q, id)
	if err != nil {
		return Detail{}, err
	}

	entry, err := s.source.store.decodeEntry(row.Connection)
	if err != nil {
		return Detail{}, err
	}

	q := sqlcgen.New(s.pool)
	finder := s.usage(q)

	usage, err := finder.Find(ctx, entry.Kind, entry.Name)
	if err != nil {
		return Detail{}, fmt.Errorf("find connection usage: %w", err)
	}

	runs, _, err := runsUsingConnection(ctx, q, entry.ID)
	if err != nil {
		return Detail{}, err
	}

	detail := managedDetail(row, entry, visibleUsages(usage))

	detail.RunIDs = runs

	return detail, nil
}

func visibleUsages(items []Usage) []Usage {
	return slices.DeleteFunc(items, func(u Usage) bool { return u.Hidden })
}

func runsUsingConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) ([]uuid.UUID, bool, error) {
	rows, err := q.ListRunsUsingConnection(
		ctx,
		sqlcgen.ListRunsUsingConnectionParams{
			Actor:        connectionActor(ctx),
			ConnectionID: id,
		},
	)
	if err != nil {
		return nil, false, fmt.Errorf("find runs using connection: %w", err)
	}

	var runs []uuid.UUID

	for _, row := range rows {
		if row.Visible {
			runs = append(runs, uuid.UUID(row.ID.Bytes))
		}
	}

	return runs, len(rows) > 0, nil
}

func managedDetail(
	row sqlcgen.ListManagedConnectionsRow,
	entry Entry,
	usage []Usage,
) Detail {
	detail := connectionDetail(entry, usage)

	detail.Mask = row.Mask
	detail.CanManage = row.CanManage

	if entry.HTTPSecretName != "" {
		detail.HTTPCredential = &CredentialLink{Linked: true}
		if row.CredentialID.Valid {
			detail.HTTPCredential.ID = uuid.UUID(row.CredentialID.Bytes)
			detail.HTTPCredential.Name = entry.HTTPSecretName
		}
	}

	if !row.LinkAllowed {
		delete(detail.Properties, "grafana")
		delete(detail.Properties, "datasource_uid")

		detail.Mask &^= 2
	}

	return detail
}

func connectionDetail(entry Entry, usage []Usage) Detail {
	fields := make(map[string]string)
	properties := splitConfig(reflect.ValueOf(entry.Config), "", fields)
	redactConfigProperties(entry.Config, properties)

	schema, _ := entry.Kind.Schema()
	secrets := make(map[string]bool)
	setSecretPresence(schema, "", fields, secrets)

	pg, _ := postgresAddress(fields["dsn"])

	return Detail{
		Postgres:   pg,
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

func managedConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (sqlcgen.ListManagedConnectionsRow, error) {
	rows, err := q.ListManagedConnections(
		ctx,
		sqlcgen.ListManagedConnectionsParams{
			Actor: connectionActor(ctx),
			ID:    pgtype.UUID{Bytes: id, Valid: true},
		},
	)
	if err != nil {
		return sqlcgen.ListManagedConnectionsRow{}, fmt.Errorf(
			"read connection: %w",
			err,
		)
	}

	if len(rows) == 0 {
		return sqlcgen.ListManagedConnectionsRow{}, ErrNotFound
	}

	if err := checkScope(
		ctx,
		q,
		rows[0].Connection.Name,
		false,
		false,
	); err != nil {
		return sqlcgen.ListManagedConnectionsRow{}, err
	}

	return rows[0], nil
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
