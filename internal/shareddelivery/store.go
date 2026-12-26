package shareddelivery

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type Pool interface {
	sqlcgen.DBTX
	db.TxBeginner
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type Store struct {
	pool Pool
}

func NewStore(pool Pool) *Store {
	return &Store{pool: pool}
}

var (
	ErrNotFound    = errors.New("shared entity not found")
	ErrKeyConflict = errors.New("shared entity key already exists")
)

type RevisionConflictError struct {
	Current int64
}

func (e *RevisionConflictError) Error() string { return "shared entity revision conflict" }

type InUseError struct {
	Usage        Usage
	AlertRuleIDs []uuid.UUID
}

func (e *InUseError) Error() string { return "shared entity is in use" }

type storedEntity struct {
	Entity

	rowID   int32
	emailID *int32
}

func (s *Store) List(
	ctx context.Context,
	kind Kind,
	q string,
	limit int64,
	offset int64,
) ([]Entity, int64, error) {
	var (
		items []Entity
		total int64
	)

	err := s.read(ctx, func(queries *sqlcgen.Queries) error {
		switch kind {
		case Recipient:
			rows, err := queries.ListRecipients(
				ctx,
				sqlcgen.ListRecipientsParams{
					Q:      q,
					Limit:  limit,
					Offset: offset,
				},
			)
			if err != nil {
				return err
			}

			for _, row := range rows {
				items = append(
					items,
					fromRecipient(sqlcgen.GetRecipientRow(row)).Entity,
				)
			}

			total, err = queries.CountRecipients(ctx, q)

			return err

		case Chat:
			rows, err := queries.ListManagedChats(
				ctx,
				sqlcgen.ListManagedChatsParams{
					Q:      q,
					Limit:  limit,
					Offset: offset,
				},
			)
			if err != nil {
				return err
			}

			for _, row := range rows {
				items = append(items, fromChat(row).Entity)
			}

			total, err = queries.CountChats(ctx, q)

			return err

		case Cron:
			rows, err := queries.ListCrons(
				ctx,
				sqlcgen.ListCronsParams{Q: q, Limit: limit, Offset: offset},
			)
			if err != nil {
				return err
			}

			if len(rows) > 0 {
				status, statusErr := readSchedulerStatus(ctx, queries)
				if statusErr != nil {
					return statusErr
				}

				for _, row := range rows {
					entity := fromCron(row).Entity

					entity.Scheduler = status
					items = append(items, entity)
				}
			}

			total, err = queries.CountCrons(ctx, q)

			return err

		default:
			return fmt.Errorf("unknown shared entity kind %q", kind)
		}
	})

	return items, total, err
}

func (s *Store) Get(
	ctx context.Context,
	kind Kind,
	id uuid.UUID,
) (Entity, Usage, error) {
	var (
		entity storedEntity
		usage  Usage
	)

	err := s.read(ctx, func(q *sqlcgen.Queries) error {
		var err error

		entity, err = getEntity(ctx, q, kind, publicID(id))
		if err != nil {
			return err
		}

		usage, err = findUsage(ctx, q, kind, entity.rowID)
		if err != nil {
			return err
		}

		usage.RunIDs, _, err = deps.RunsUsingDeliveryResource(
			ctx,
			q,
			string(kind),
			entity.rowID,
		)
		if err != nil {
			return err
		}

		if kind == Cron {
			entity.Scheduler, err = readSchedulerStatus(ctx, q)
		}

		return err
	})

	return entity.Entity, usage, err
}

func readSchedulerStatus(
	ctx context.Context,
	q *sqlcgen.Queries,
) (*models.SchedulerStatus, error) {
	row, err := q.GetSchedulerState(ctx)
	if err != nil {
		return nil, fmt.Errorf("read scheduler status: %w", err)
	}

	return &models.SchedulerStatus{
		DesiredRevision: row.DesiredRevision,
		AppliedRevision: row.AppliedRevision,
		State:           row.State,
	}, nil
}

func (s *Store) read(
	ctx context.Context,
	fn func(*sqlcgen.Queries) error,
) error {
	return pgx.BeginTxFunc(
		ctx,
		s.pool,
		pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error { return fn(sqlcgen.New(tx)) },
	)
}

func (s *Store) Create(
	ctx context.Context,
	kind Kind,
	input WriteInput,
) (Entity, error) {
	var created storedEntity

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		var err error

		created, err = createEntity(ctx, q, kind, input)
		if err != nil {
			return err
		}

		if kind == Cron {
			status, bumpErr := db.BumpSchedulerRevision(ctx, q)

			created.Scheduler = &status

			return bumpErr
		}

		return nil
	})
	if isKeyConflict(err) {
		return Entity{}, ErrKeyConflict
	}

	return created.Entity, err
}

func createEntity(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	input WriteInput,
) (storedEntity, error) {
	id := publicID(uuid.New())
	if err := writeEntity(ctx, q, kind, id, nil, input, Usage{}); err != nil {
		return storedEntity{}, err
	}

	created, err := getEntity(ctx, q, kind, id)
	if err != nil {
		return storedEntity{}, err
	}

	return created, writeAudit(
		ctx,
		q,
		kind,
		"create",
		created.ID,
		nil,
		&created.Entity,
		[]Report{},
	)
}

func isKeyConflict(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)

	return ok && pgErr.Code == "23505" &&
		(pgErr.ConstraintName == "chats_chat_id_ch_type_key" ||
			pgErr.ConstraintName == "recipients_name_key" || pgErr.ConstraintName == "crons_name_key")
}

func (s *Store) Update(
	ctx context.Context,
	kind Kind,
	id uuid.UUID,
	revision int64,
	input WriteInput,
) (Entity, []Report, error) {
	var updated storedEntity

	usage, status, err := s.mutate(
		ctx,
		kind,
		id,
		revision,
		func(q *sqlcgen.Queries, before storedEntity, usage Usage) error {
			if kind == Recipient &&
				input.Recipient.Type == models.SambaRecipient {
				ruleIDs, inUse, err := deps.AlertRulesUsingRecipient(
					ctx,
					q,
					before.rowID,
				)
				if err != nil {
					return err
				}

				if inUse {
					return &InUseError{AlertRuleIDs: ruleIDs}
				}
			}

			if err := writeEntity(
				ctx,
				q,
				kind,
				publicID(id),
				&before,
				input,
				usage,
			); err != nil {
				return err
			}

			var err error

			updated, err = getEntity(ctx, q, kind, publicID(id))
			if err != nil {
				return err
			}

			return writeAudit(
				ctx,
				q,
				kind,
				"update",
				id,
				&before.Entity,
				&updated.Entity,
				usage.Reports,
			)
		},
	)

	updated.Scheduler = status

	return updated.Entity, usage.Reports, err
}

func (s *Store) Delete(
	ctx context.Context,
	kind Kind,
	id uuid.UUID,
	revision int64,
) (*models.SchedulerStatus, error) {
	_, status, err := s.mutate(
		ctx,
		kind,
		id,
		revision,
		func(q *sqlcgen.Queries, before storedEntity, usage Usage) error {
			var ruleIDs []uuid.UUID

			var ruleInUse bool

			if kind == Recipient {
				var err error

				// Блокировка получателя в mutate сериализует удаление со вставкой ссылок по FK.
				ruleIDs, ruleInUse, err = deps.AlertRulesUsingRecipient(
					ctx,
					q,
					before.rowID,
				)
				if err != nil {
					return err
				}
			}

			var err error

			var runInUse bool

			usage.RunIDs, runInUse, err = deps.RunsUsingDeliveryResource(
				ctx,
				q,
				string(kind),
				before.rowID,
			)
			if err != nil {
				return err
			}

			if usage.hiddenReports || len(usage.Reports) != 0 ||
				ruleInUse ||
				runInUse ||
				(usage.Recipients != nil && len(*usage.Recipients) != 0) {
				return &InUseError{Usage: usage, AlertRuleIDs: ruleIDs}
			}

			if err := deleteEntity(
				ctx,
				q,
				kind,
				publicID(id),
				before.emailID,
			); err != nil {
				return err
			}

			return writeAudit(
				ctx,
				q,
				kind,
				"delete",
				id,
				&before.Entity,
				nil,
				usage.Reports,
			)
		},
	)

	return status, err
}

func (s *Store) mutate(
	ctx context.Context,
	kind Kind,
	id uuid.UUID,
	revision int64,
	fn func(*sqlcgen.Queries, storedEntity, Usage) error,
) (Usage, *models.SchedulerStatus, error) {
	var (
		usage  Usage
		status *models.SchedulerStatus
	)

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		lock, err := lockRevision(ctx, q, kind, publicID(id))
		if err != nil {
			return err
		}

		if revision != lock {
			return &RevisionConflictError{Current: lock}
		}

		before, err := getEntity(ctx, q, kind, publicID(id))
		if err != nil {
			return err
		}

		usage, err = findUsage(ctx, q, kind, before.rowID)
		if err != nil {
			return err
		}

		if err := fn(q, before, usage); err != nil {
			return err
		}

		if kind == Cron {
			updated, bumpErr := db.BumpSchedulerRevision(ctx, q)

			status = &updated

			return bumpErr
		}

		return nil
	})

	return usage, status, err
}

func findUsage(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id int32,
) (Usage, error) {
	usage := Usage{Reports: []Report{}}

	switch kind {
	case Recipient:
		rows, err := deps.ReportsUsingRecipient(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		for _, row := range rows {
			if !row.Visible {
				usage.hiddenReports = true

				continue
			}

			usage.Reports = append(
				usage.Reports,
				Report{uuid.UUID(row.ID.Bytes), row.Name, row.Archived},
			)
		}

	case Chat:
		rows, err := deps.ReportsUsingChat(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		for _, row := range rows {
			if !row.Visible {
				usage.hiddenReports = true

				continue
			}

			usage.Reports = append(
				usage.Reports,
				Report{uuid.UUID(row.ID.Bytes), row.Name, row.Archived},
			)
		}

		recipients, err := deps.RecipientsUsingChat(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		refs := make([]RecipientRef, 0, len(recipients))
		for _, row := range recipients {
			refs = append(
				refs,
				RecipientRef{uuid.UUID(row.PublicID.Bytes), row.Name},
			)
		}

		usage.Recipients = &refs

	case Cron:
		rows, err := deps.ReportsUsingCron(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		for _, row := range rows {
			if !row.Visible {
				usage.hiddenReports = true

				continue
			}

			usage.Reports = append(
				usage.Reports,
				Report{uuid.UUID(row.ID.Bytes), row.Name, row.Archived},
			)
		}

	default:
		return Usage{}, fmt.Errorf("unknown shared entity kind %q", kind)
	}

	return usage, nil
}

func getEntity(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id pgtype.UUID,
) (storedEntity, error) {
	switch kind {
	case Recipient:
		row, err := q.GetRecipient(ctx, id)

		return fromRecipient(row), notFound(err)

	case Chat:
		row, err := q.GetChat(ctx, id)

		return fromChat(row), notFound(err)

	case Cron:
		row, err := q.GetCron(ctx, id)

		return fromCron(row), notFound(err)

	default:
		return storedEntity{}, fmt.Errorf("unknown shared entity kind %q", kind)
	}
}

func lockRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id pgtype.UUID,
) (int64, error) {
	var (
		rev int64
		err error
	)

	switch kind {
	case Recipient:
		rev, err = q.LockRecipient(ctx, id)
	case Chat:
		rev, err = q.LockChat(ctx, id)
	case Cron:
		rev, err = q.LockCron(ctx, id)
	default:
		return 0, fmt.Errorf("unknown shared entity kind %q", kind)
	}

	return rev, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

func publicID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func fromRecipient(row sqlcgen.GetRecipientRow) storedEntity {
	entity := Entity{
		ID:       uuid.UUID(row.PublicID.Bytes),
		Revision: row.Revision,
		Name:     &row.Name,
		Type:     row.Type,
	}
	if row.Type != nil {
		switch *row.Type {
		case "tg", "max":
			if row.ChatPublicID.Valid {
				entity.ChatID = new(uuid.UUID(row.ChatPublicID.Bytes).String())
			}

			entity.ThreadID = row.ThreadID
			entity.NeedDeleteAfterEndOfDay = row.NeedDeleteAfterEndOfDay

		case "email":
			if row.Subject != nil {
				entity.Email = &Email{
					Dest:    row.Dest,
					Copy:    row.Copy,
					Subject: *row.Subject,
					Body:    row.Body,
				}
			}

		case "smb":
			entity.RemotePath = row.RemotePath
		}
	}

	return storedEntity{Entity: entity, rowID: row.ID, emailID: row.EmailID}
}

func fromChat(row sqlcgen.Chat) storedEntity {
	return storedEntity{
		rowID: row.ID,
		ID: uuid.UUID(
			row.PublicID.Bytes,
		),
		Revision:    row.Revision,
		ChatID:      new(strconv.FormatInt(row.ChatID, 10)),
		Channel:     &row.ChType,
		Type:        &row.Type,
		Title:       row.Title,
		Description: row.Description,
		Active:      &row.IsActive,
		Membership:  &row.Membership,
	}
}

func fromCron(row sqlcgen.Cron) storedEntity {
	return storedEntity{
		rowID: row.ID,
		ID: uuid.UUID(
			row.PublicID.Bytes,
		),
		Revision:    row.Revision,
		Name:        &row.Name,
		Cron:        &row.Cron,
		Description: row.Description,
		Enabled:     &row.IsActive,
		EventType:   &row.EventType,
	}
}

func writeAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	action string,
	id uuid.UUID,
	before, after *Entity,
	reports []Report,
) error {
	return audit.Write(ctx, q, audit.Event{
		Action:     string(kind) + "." + action,
		ObjectType: string(kind),
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
		Details: map[string]any{
			"before":           before,
			"after":            after,
			"affected_reports": reports,
		},
	})
}
