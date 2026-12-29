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

func (s *Store) Pool() Pool { return s.pool }

func actorID(ctx context.Context) pgtype.UUID {
	p, ok := auth.PrincipalFrom(ctx)

	return pgtype.UUID{Bytes: p.AccountID, Valid: ok}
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
	Usage Usage
}

func (e *InUseError) Error() string { return "shared entity is in use" }

type storedEntity struct {
	Entity

	rowID        int32
	emailID      *int32
	hiddenThread *int32
}

func (s *Store) List(
	ctx context.Context,
	kind Kind,
	q string,
	limit int64,
	offset int64,
) ([]Entity, int64, error) {
	return s.ListForPurpose(ctx, kind, q, limit, offset, false)
}

func (s *Store) ListForPurpose(
	ctx context.Context,
	kind Kind,
	q string,
	limit, offset int64,
	use bool,
) ([]Entity, int64, error) {
	actor := actorID(ctx)
	mask := int32(1)

	principal, _ := auth.PrincipalFrom(ctx)
	switch {
	case use:
		mask = 2
	case kind == Cron && principal.Method == audit.MethodBot:
		// В меню Telegram каждая строка — кнопка переключения расписания.
		mask = 5
	}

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
					Actor: actor, RequiredMask: mask,
					Q:      q,
					Limit:  limit,
					Offset: offset,
				},
			)
			if err != nil {
				return err
			}

			items, err = recipientEntities(ctx, queries, rows, use)
			if err != nil {
				return err
			}

			total, err = queries.CountRecipients(
				ctx,
				sqlcgen.CountRecipientsParams{
					Actor:        actor,
					RequiredMask: mask,
					Q:            q,
				},
			)

			return err

		case Chat:
			rows, err := queries.ListManagedChats(
				ctx,
				sqlcgen.ListManagedChatsParams{
					Actor: actor, RequiredMask: mask,
					Q:      q,
					Limit:  limit,
					Offset: offset,
				},
			)
			if err != nil {
				return err
			}

			channels, err := queries.ActiveDeliveryBots(ctx)
			if err != nil {
				return err
			}

			for _, row := range rows {
				e := fromChat(row.Chat).Entity

				e.Actions = auth.NewObjectActions(row.Mask, row.CanManage)

				issue := chatIssue(channels, row.Chat, e.Actions.View)

				if use {
					e = Entity{
						ID:      e.ID,
						Title:   e.Title,
						Channel: e.Channel,
						Active:  e.Active,
						Actions: e.Actions,
					}
					if e.Actions.View {
						e.Membership = &row.Chat.Membership
					} else {
						e.Active = new(issue == nil)
					}
				}

				e.DeliveryIssue = issue
				items = append(items, e)
			}

			total, err = queries.CountChats(
				ctx,
				sqlcgen.CountChatsParams{
					Actor:        actor,
					RequiredMask: mask,
					Q:            q,
				},
			)

			return err

		case Cron:
			rows, err := queries.ListCrons(
				ctx,
				sqlcgen.ListCronsParams{
					Actor:        actor,
					RequiredMask: mask,
					Q:            q,
					Limit:        limit,
					Offset:       offset,
				},
			)
			if err != nil {
				return err
			}

			var status *models.SchedulerStatus

			if len(rows) > 0 && !use {
				status, err = readSchedulerStatus(ctx, queries)
				if err != nil {
					return err
				}
			}

			for _, row := range rows {
				e := fromCron(row.Cron).Entity

				e.Actions = auth.NewObjectActions(row.Mask, row.CanManage)
				e.Scheduler = status

				if use {
					e = Entity{
						ID:      e.ID,
						Name:    e.Name,
						Enabled: e.Enabled,
						Actions: e.Actions,
					}
				}

				items = append(items, e)
			}

			total, err = queries.CountCrons(
				ctx,
				sqlcgen.CountCronsParams{
					Actor:        actor,
					RequiredMask: mask,
					Q:            q,
				},
			)

			return err

		default:
			return fmt.Errorf("unknown shared entity kind %q", kind)
		}
	})

	return items, total, err
}

func recipientEntities(
	ctx context.Context,
	queries *sqlcgen.Queries,
	rows []sqlcgen.ListRecipientsRow,
	use bool,
) ([]Entity, error) {
	ids := make([]int32, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}

	issues, err := RecipientIssues(ctx, queries, ids)
	if err != nil {
		return nil, err
	}

	items := make([]Entity, 0, len(rows))
	for _, row := range rows {
		e := fromRecipient(sqlcgen.GetRecipientRow(row)).Entity
		if use {
			e = Entity{
				ID:        e.ID,
				Name:      e.Name,
				Type:      e.Type,
				Available: new(issues[row.ID] == nil),
				Actions:   e.Actions,
			}
		}

		e.DeliveryIssue = issues[row.ID]
		items = append(items, e)
	}

	return items, nil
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

		actions, err := sharedActions(ctx, q, kind, id)
		if err != nil {
			return err
		}

		entity, err = getEntity(ctx, q, kind, publicID(id))
		entity.Actions = actions

		if err != nil {
			return err
		}

		usage, err = findUsage(ctx, q, kind, entity)
		if err != nil {
			return err
		}

		var hidden bool

		usage.RunIDs, hidden, err = deps.RunsUsingDeliveryResource(
			ctx,
			q,
			string(kind),
			entity.rowID,
		)
		if err != nil {
			return err
		}

		usage.Incomplete = usage.Incomplete || hidden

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

	if err := q.SetDeliveryCreator(
		ctx,
		sqlcgen.SetDeliveryCreatorParams{Actor: actorID(ctx), ID: id},
	); err != nil {
		return storedEntity{}, err
	}

	created, err := getEntity(ctx, q, kind, id)

	created.Actions = auth.NewObjectActions(7, true)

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
		revision, false,
		func(q *sqlcgen.Queries, before storedEntity, usage Usage) error {
			if kind == Recipient &&
				input.Recipient.Type == models.SambaRecipient &&
				(len(usage.AlertRuleIDs) > 0 || usage.hiddenRules) {
				return &InUseError{
					Usage: Usage{AlertRuleIDs: usage.AlertRuleIDs},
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
			updated.Actions = before.Actions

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
		revision, true,
		func(q *sqlcgen.Queries, before storedEntity, usage Usage) error {
			var err error

			var hiddenRuns bool

			usage.RunIDs, hiddenRuns, err = deps.RunsUsingDeliveryResource(
				ctx,
				q,
				string(kind),
				before.rowID,
			)
			if err != nil {
				return err
			}

			usage.Incomplete = usage.Incomplete || hiddenRuns
			if usage.Incomplete || len(usage.Reports) != 0 ||
				len(usage.AlertRuleIDs) > 0 || len(usage.RunIDs) > 0 ||
				(usage.Recipients != nil && len(*usage.Recipients) != 0) {
				return &InUseError{Usage: usage}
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
	revision int64, manage bool,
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

		actions, err := checkWrite(ctx, q, kind, id, manage)
		if err != nil {
			return err
		}

		if revision != lock {
			return &RevisionConflictError{Current: lock}
		}

		before, err := getEntity(ctx, q, kind, publicID(id))

		before.Actions = actions

		if err != nil {
			return err
		}

		usage, err = findUsage(ctx, q, kind, before)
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
	entity storedEntity,
) (Usage, error) {
	id := entity.rowID
	usage := Usage{Reports: []Report{}}

	switch kind {
	case Recipient:
		rules, err := deps.AlertRulesUsingRecipient(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		for _, rule := range rules {
			if !rule.Visible {
				usage.hiddenRules = true

				continue
			}

			ruleID := uuid.UUID(rule.ID.Bytes)

			usage.AlertRuleIDs = append(usage.AlertRuleIDs, ruleID)
			usage.AlertRules = append(
				usage.AlertRules,
				AlertRuleRef{ruleID, rule.Name, rule.Enabled},
			)
		}

		usage.Incomplete = usage.hiddenRules

		rows, err := deps.ReportsUsingRecipient(ctx, q, id)
		if err != nil {
			return Usage{}, err
		}

		for _, row := range rows {
			if !row.Visible {
				usage.Incomplete = true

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
				usage.Incomplete = true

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
			if !row.Visible {
				usage.Incomplete = true

				continue
			}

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
				usage.Incomplete = true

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

	// Личные настройки рассылок не раскрываем даже администратору справочника.
	if !usage.Incomplete && (kind == Cron || kind == Recipient) {
		used, err := q.DashboardDeliveryUses(ctx, publicID(entity.ID))
		if err != nil {
			return Usage{}, err
		}

		usage.Incomplete = used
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
		row, err := q.GetRecipient(
			ctx,
			sqlcgen.GetRecipientParams{PublicID: id, Actor: actorID(ctx)},
		)
		if err != nil {
			return storedEntity{}, notFound(err)
		}

		e := fromRecipient(row)
		issues, err := RecipientIssues(ctx, q, []int32{row.ID})

		e.DeliveryIssue = issues[row.ID]

		return e, err

	case Chat:
		row, err := q.GetChat(ctx, id)
		if err != nil {
			return storedEntity{}, notFound(err)
		}

		e := fromChat(row)
		channels, err := q.ActiveDeliveryBots(ctx)

		e.DeliveryIssue = chatIssue(channels, row, true)

		return e, err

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
			if row.ChatPublicID.Valid && row.ChatMask&3 != 0 {
				entity.ChatID = new(uuid.UUID(row.ChatPublicID.Bytes).String())
			}

			if row.ChatMask&1 != 0 {
				entity.ThreadID = row.ThreadID
			}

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

	entity.Actions = auth.NewObjectActions(row.Mask, row.CanManage)

	return storedEntity{
		Entity:       entity,
		rowID:        row.ID,
		emailID:      row.EmailID,
		hiddenThread: row.ThreadID,
	}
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

func (s *Store) CheckWrite(
	ctx context.Context,
	kind Kind,
	id uuid.UUID,
	manage bool,
) error {
	_, err := checkWrite(ctx, sqlcgen.New(s.pool), kind, id, manage)

	return err
}

func checkWrite(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id uuid.UUID,
	manage bool,
) (auth.ObjectActions, error) {
	actions, err := sharedActions(ctx, q, kind, id)
	if err == nil && (!actions.Edit || (manage && !actions.Manage)) {
		return actions, auth.ErrPermissionDenied
	}

	return actions, err
}

func sharedActions(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind Kind,
	id uuid.UUID,
) (auth.ObjectActions, error) {
	row, err := q.CheckSharedActions(
		ctx,
		sqlcgen.CheckSharedActionsParams{
			Actor:    actorID(ctx),
			ID:       publicID(id),
			Resource: string(kind),
		},
	)
	if err != nil {
		return auth.ObjectActions{}, notFound(err)
	}

	actions := auth.NewObjectActions(row.Mask, row.CanManage)
	if !actions.View {
		return actions, ErrNotFound
	}

	return actions, nil
}
