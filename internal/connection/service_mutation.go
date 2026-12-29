package connection

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrSecretNameConflict = errors.New("HTTP credential name already reserved")
	ErrForbidden          = errors.New("connection access denied")
	ErrRevisionRequired   = errors.New("connection revision is required")
	ErrRevisionConflict   = errors.New("connection revision conflict")
	ErrInvalidMutation    = errors.New("invalid connection mutation")
	ErrNameConflict       = errors.New(
		"connection name already reserved",
	)
	ErrResourceInUse  = errors.New("connection is in use")
	ErrMutationFailed = errors.New("connection mutation failed")
)

// RevisionConflictError сообщает текущую версию подключения или связанного секрета.
type RevisionConflictError struct {
	Current  int64
	SecretID uuid.UUID
}

func (e *RevisionConflictError) Error() string { return ErrRevisionConflict.Error() }
func (e *RevisionConflictError) Unwrap() error { return ErrRevisionConflict }

// InUseError перечисляет отчёты и подключения Prometheus, удерживающие ресурс.
type InUseError struct {
	Usage       []Usage
	RunIDs      []uuid.UUID
	Connections []uuid.UUID
}

func (e *InUseError) Error() string { return ErrResourceInUse.Error() }
func (e *InUseError) Unwrap() error { return ErrResourceInUse }

type mutationValidationError string

func (e mutationValidationError) Error() string { return string(e) }
func (e mutationValidationError) Unwrap() error { return ErrInvalidMutation }

func invalidMutation(
	message string,
) error {
	return mutationValidationError(message)
}

// Create сохраняет подключение и записывает аудит в той же транзакции.
func (s *Service) Create(
	ctx context.Context,
	input WriteInput,
) (Detail, error) {
	var detail Detail

	err := s.mutate(ctx, func(store *Store, actor Actor) error {
		cfg, link, err := s.prepareConfig(ctx, store.q, input, Entry{})
		if err != nil {
			return err
		}

		id, err := store.insert(ctx, input.Kind, input.Name, cfg, actor, link)
		if err != nil {
			return err
		}

		row, err := store.q.GetConnectionByID(ctx, id)
		if err != nil {
			return err
		}

		detail = connectionDetail(Entry{
			ID: id, Name: row.Name, Kind: input.Kind, Config: cfg,
			Revision: row.Revision, UpdatedAt: row.UpdatedAt, UpdatedBy: actor,
		}, nil)

		detail.Mask, detail.CanManage = 7, true
		detail.HTTPCredential = link

		return writeMutationAudit(ctx, store.q, "create", nil, &detail)
	})
	if err != nil {
		return Detail{}, err
	}

	return detail, nil
}

// Update меняет свойства и секреты, проверяя версию под блокировкой.
func (s *Service) Update(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input WriteInput,
) (Detail, error) {
	var detail Detail

	err := s.mutate(ctx, func(store *Store, actor Actor) error {
		access, err := lockConnection(ctx, store.q, id, revision, false)
		if err != nil {
			return err
		}

		row := access.Connection
		if input.Name != row.Name || string(input.Kind) != row.Kind {
			return invalidMutation("connection name and kind are immutable")
		}

		entry, err := store.decodeEntry(row)
		if err != nil {
			return err
		}

		cfg, link, err := s.prepareConfig(ctx, store.q, input, entry)
		if err != nil {
			return err
		}

		usage, err := s.usage(store.q).
			Find(ctx, entry.Kind, entry.Name)
		if err != nil {
			return err
		}

		old, wasHTTP := entry.Config.(HTTPConfig)
		next, isHTTP := cfg.(HTTPConfig)
		changed := !isHTTP || !wasHTTP ||
			!reflect.DeepEqual(row.HttpSecretName, link.secretName()) ||
			!sameHTTPConfig(old, next)

		if input.Kind == Postgres {
			changed = !reflect.DeepEqual(entry.Config, cfg)
		}

		before := connectionDetail(entry, nil)

		if changed {
			entry, err = store.update(ctx, entry, cfg, actor, link)
			if err != nil {
				return err
			}
		}

		// Проверяем всех потребителей по итоговому адресу внутри той же транзакции.
		if cmd := input.HTTPCredential; cmd != nil &&
			cmd.Action == replaceCredential {
			_, link, err = s.httpCredential(
				ctx,
				store.q,
				cfg,
				cmd,
				entry.HTTPSecretName,
				false,
			)
			if err != nil {
				return err
			}
		}

		if !changed {
			detail = managedDetail(access, entry, visibleUsages(usage))

			return nil
		}

		if isHTTP && old.BaseURL != next.BaseURL {
			if checkErr := checkHTTPDestinations(
				ctx,
				store.q,
				next.BaseURL,
				usage,
			); checkErr != nil {
				return checkErr
			}
		}

		detail = connectionDetail(entry, visibleUsages(usage))
		detail.Mask, detail.CanManage = access.Mask, access.CanManage
		detail.HTTPCredential = link

		return writeMutationAudit(ctx, store.q, "update", &before, &detail)
	})
	if err != nil {
		return Detail{}, err
	}

	return detail, nil
}

func (store *Store) update(
	ctx context.Context,
	entry Entry,
	cfg any,
	actor Actor,
	link *CredentialLink,
) (Entry, error) {
	properties, ciphertext, err := store.encodeConfig(
		entry.Kind,
		entry.Name,
		cfg,
	)
	if err != nil {
		return Entry{}, err
	}

	updated, err := store.q.UpdateConnection(
		ctx,
		sqlcgen.UpdateConnectionParams{
			ID:             entry.ID,
			Properties:     properties,
			Secrets:        ciphertext,
			HttpSecretName: link.secretName(),
			UpdatedByID:    actor.ID,
			UpdatedByLogin: actor.Login,
		},
	)
	if err != nil {
		return Entry{}, err
	}

	if datasetDestinationChanged(entry.Config, cfg) {
		if err := store.q.InvalidateDatasetPermissions(
			ctx,
			entry.ID,
		); err != nil {
			return Entry{}, err
		}

		if err := store.q.InvalidateDashboardConnection(
			ctx,
			entry.ID,
		); err != nil {
			return Entry{}, err
		}
	}

	entry.Config = cfg
	entry.Revision = updated.Revision
	entry.UpdatedAt = updated.UpdatedAt
	entry.UpdatedBy = actor

	return entry, nil
}

func datasetDestinationChanged(before, after any) bool {
	old, ok := before.(PostgresConfig)
	if !ok {
		properties := splitConfig(
			reflect.ValueOf(before),
			"",
			make(map[string]string),
		)

		return destinationChanged(properties, reflect.ValueOf(after))
	}

	next, ok := after.(PostgresConfig)
	if !ok {
		return true
	}

	if old.DSN == next.DSN {
		return false
	}

	a, errA := old.DatasetDestination()
	b, errB := next.DatasetDestination()

	return errA != nil || errB != nil || a != b
}

// DatasetDestination идентифицирует базу и резервные серверы независимо от пароля.
func (c PostgresConfig) DatasetDestination() (string, error) {
	cfg, err := pgx.ParseConfig(c.DSN.Value())
	if err != nil {
		return "", errors.New("invalid dataset destination")
	}

	var key strings.Builder

	fmt.Fprintf(
		&key,
		"%q/%q:%d",
		cmp.Or(cfg.Database, cfg.User),
		cfg.Host,
		cfg.Port,
	)

	for _, fallback := range cfg.Fallbacks {
		fmt.Fprintf(&key, "/%q:%d", fallback.Host, fallback.Port)
	}

	return key.String(), nil
}

// Delete удаляет подключение, если версия совпадает и зависимостей нет.
func (s *Service) Delete(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	return s.mutate(ctx, func(store *Store, _ Actor) error {
		access, err := lockConnection(ctx, store.q, id, revision, true)
		if err != nil {
			return err
		}

		row := access.Connection
		if IsLocal(row.Name) {
			return ErrForbidden
		}

		kind := Kind(row.Kind)

		usage, err := s.usage(store.q).Find(ctx, kind, row.Name)
		if err != nil {
			return err
		}

		runs, inUse, err := runsUsingConnection(ctx, store.q, row.ID)
		if err != nil {
			return err
		}

		inUse = inUse || len(usage) > 0

		dependent := &InUseError{Usage: visibleUsages(usage), RunIDs: runs}

		if kind == Grafana {
			ids, lookupErr := store.q.ListPrometheusDependencies(
				ctx,
				sqlcgen.ListPrometheusDependenciesParams{
					Actor:       connectionActor(ctx),
					GrafanaName: row.Name,
				},
			)
			if lookupErr != nil {
				return lookupErr
			}

			inUse = inUse || len(ids) > 0
			for _, id := range ids {
				if !id.Visible {
					continue
				}

				dependent.Connections = append(
					dependent.Connections,
					uuid.UUID(id.ID.Bytes),
				)
			}
		}

		if inUse {
			return dependent
		}

		entry, err := store.decodeEntry(row)
		if err != nil {
			return err
		}

		if err := store.q.DeleteConnection(ctx, row.ID); err != nil {
			return err
		}

		before := connectionDetail(entry, nil)

		return writeMutationAudit(ctx, store.q, "delete", &before, nil)
	})
}

func lockConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	revision int64,
	manage bool,
) (sqlcgen.ListManagedConnectionsRow, error) {
	var zero sqlcgen.ListManagedConnectionsRow

	if revision <= 0 {
		return zero, ErrRevisionRequired
	}

	_, err := q.LockConnectionByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, ErrNotFound
	}

	if err != nil {
		return zero, err
	}

	// Отдельный SELECT видит отзыв прав во время ожидания блокировки.
	row, err := managedConnection(ctx, q, id)
	if err != nil {
		return zero, err
	}

	if row.Mask&4 == 0 || manage && !row.CanManage {
		return zero, ErrForbidden
	}

	if row.Connection.Revision != revision {
		return zero, &RevisionConflictError{Current: row.Connection.Revision}
	}

	return row, nil
}

func checkGrafana(ctx context.Context, q *sqlcgen.Queries, name string) error {
	ok, err := q.CanUseGrafana(
		ctx,
		sqlcgen.CanUseGrafanaParams{Actor: connectionActor(ctx), Name: name},
	)
	if err != nil {
		return err
	}

	if !ok {
		return ErrNotFound
	}

	return nil
}

func (s *Service) prepareConfig(
	ctx context.Context,
	q *sqlcgen.Queries,
	input WriteInput,
	prior Entry,
) (any, *CredentialLink, error) {
	if cmd := input.HTTPCredential; cmd != nil && cmd.Action == "create" &&
		(IsLocal(prior.Name) || ScopeFrom(ctx).DraftID != uuid.Nil) {
		return nil, nil, invalidMutation(
			"use local credentials or an existing secret",
		)
	}

	// Grafana не может исчезнуть между проверкой ссылки и записью Prometheus.
	cfg, err := prepareConnectionInput(
		input,
		prior,
		func(grafana string) error {
			if _, err := q.LockGrafanaForPrometheus(ctx, grafana); err != nil {
				return err
			}

			return checkGrafana(ctx, q, grafana)
		},
	)
	if err != nil || !input.linked(prior.HTTPSecretName) {
		return cfg, nil, err
	}

	if cmd := input.HTTPCredential; cmd != nil &&
		cmd.Action == replaceCredential {
		if prior.HTTPSecretName == "" {
			return nil, nil, ErrInvalidMutation
		}

		return cfg, &CredentialLink{
			Linked: true,
			ID:     cmd.ID,
			Name:   prior.HTTPSecretName,
		}, nil
	}

	return s.httpCredential(
		ctx,
		q,
		cfg,
		input.HTTPCredential,
		prior.HTTPSecretName,
		false,
	)
}

func prepareConnectionInput(
	input WriteInput,
	prior Entry,
	findGrafana func(string) error,
) (any, error) {
	if !validConnectionName(input.Name) {
		return nil, invalidMutation("invalid connection name")
	}

	cfg, err := input.config(prior)
	if err != nil {
		return nil, err
	}

	field, raw := publicURL(cfg)
	if field != "" && raw == "" && input.Kind != Prometheus {
		return nil, invalidMutation("connection URL is required")
	}

	if c, ok := cfg.(AppMetricaConfig); ok && c.OAuthToken == "" {
		return nil, invalidMutation("OAuth token is required")
	}

	if validateStoredProperties(cfg) != nil {
		return nil, invalidMutation("invalid public connection properties")
	}

	var lookupErr error

	validation := input.Kind.Validate(cfg, func(grafana string) bool {
		lookupErr = findGrafana(grafana)

		return lookupErr == nil
	})

	if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) &&
		!errors.Is(lookupErr, ErrNotFound) {
		return nil, lookupErr
	}

	if validation != nil {
		return nil, invalidMutation("invalid connection configuration")
	}

	return cfg, nil
}

func (s *Service) mutate(
	ctx context.Context,
	operation func(*Store, Actor) error,
) error {
	caller, ok := audit.ActorFrom(ctx)
	if !ok {
		return ErrMutationFailed
	}

	actor := Actor{
		ID:    pgtype.UUID{Bytes: caller.ID, Valid: caller.ID != uuid.Nil},
		Login: caller.Login,
	}
	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := checkEditor(ctx, q); err != nil {
			return err
		}

		return operation(NewStore(q, s.source.store.cipher), actor)
	})

	return safeMutationError(err)
}

// Ошибки PostgreSQL и декодирования могут включать переданные значения.
func safeMutationError(err error) error {
	if err == nil {
		return nil
	}

	if inUse, ok := errors.AsType[*InUseError](err); ok {
		return inUse
	}

	if revision, ok := errors.AsType[*RevisionConflictError](err); ok {
		return revision
	}

	if invalid, ok := errors.AsType[mutationValidationError](err); ok {
		return invalid
	}

	for _, known := range []error{ErrSecretNameConflict, ErrNameConflict, ErrInvalidMutation, ErrForbidden, ErrNotFound, ErrRevisionRequired, ErrNoSecretsKey, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}

	var dbErr *pgconn.PgError

	if errors.As(err, &dbErr) && dbErr.Code == "23505" &&
		(dbErr.ConstraintName == "connections_kind_name_key" || dbErr.ConstraintName == "source_access_resource_name_key") {
		return ErrNameConflict
	}

	return ErrMutationFailed
}

func writeMutationAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	action string,
	before, after *Detail,
) error {
	var id uuid.UUID

	fields := make(map[string]any)

	if before != nil {
		id = before.ID
		fields["before"] = mutationAuditState(*before)
	}

	if after != nil {
		id = after.ID
		fields["after"] = mutationAuditState(*after)

		reports := make([]uuid.UUID, 0, len(after.Usage))

		for _, usage := range after.Usage {
			reports = append(reports, usage.ReportID)
		}

		fields["report_ids"] = reports
	}

	return audit.Write(ctx, q, audit.Event{
		Action: fmt.Sprintf("connection.%s", action), ObjectType: "connection",
		ObjectKey: id.String(), Result: audit.ResultSuccess, Details: fields,
	})
}

func mutationAuditState(detail Detail) map[string]any {
	state := map[string]any{"kind": detail.Kind, "revision": detail.Revision}
	if !IsLocal(detail.Name) {
		state["name"] = detail.Name
		state["properties"] = detail.Properties
		state["secrets"] = detail.Secrets
	}

	return state
}

func checkEditor(ctx context.Context, q *sqlcgen.Queries) error {
	_, err := q.LockConnectionEditor(ctx, connectionActor(ctx))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}

	return err
}
