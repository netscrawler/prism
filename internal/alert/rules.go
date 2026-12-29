package alert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrRuleNameConflict означает, что имя правила уже занято.
var ErrRuleNameConflict = errors.New("alert rule name is already in use")

type (
	// Scope определяет объекты, к которым применяется правило.
	Scope struct {
		Kind string      `json:"kind"`
		IDs  []uuid.UUID `json:"ids"`
	}

	// Rule содержит настройки и актуальную ревизию правила.
	Rule struct {
		DeliveryIssue   *shareddelivery.DeliveryIssue `json:"delivery_issue,omitempty"`
		ID              uuid.UUID                     `json:"id"`
		Name            string                        `json:"name"`
		Enabled         bool                          `json:"enabled"`
		Scope           Scope                         `json:"scope"`
		Events          []string                      `json:"events"`
		Recipient       uuid.UUID                     `json:"recipient,omitzero"`
		CooldownMinutes int32                         `json:"cooldown_minutes"`
		Actions         auth.ObjectActions            `json:"actions"`
		OwnerMissing    bool                          `json:"owner_missing"`
		Revision        int64                         `json:"revision"`
	}

	// RuleInput — изменяемые поля правила.
	RuleInput struct {
		Name            string    `json:"name"`
		Enabled         *bool     `json:"enabled"`
		Scope           Scope     `json:"scope"`
		Events          []string  `json:"events"`
		Recipient       uuid.UUID `json:"recipient"`
		CooldownMinutes *int32    `json:"cooldown_minutes"`
	}

	// RuleValidationError описывает недопустимое поле правила.
	RuleValidationError struct {
		Path    string
		Code    string
		Message string
	}

	// RuleStore читает правила и записывает их вместе с аудитом.
	RuleStore struct {
		pool *pgxpool.Pool
		log  *slog.Logger
	}
)

func (e *RuleValidationError) Error() string { return e.Message }

// NewRuleStore создаёт хранилище правил алертов.
func NewRuleStore(pool *pgxpool.Pool, log *slog.Logger) *RuleStore {
	return &RuleStore{pool: pool, log: log}
}

func (s *RuleStore) Pool() *pgxpool.Pool { return s.pool }

func (s *RuleStore) List(
	ctx context.Context,
	search string,
	enabled *bool,
	limit, offset int64,
) ([]Rule, int, error) {
	var (
		items []Rule
		total int64
	)

	err := pgx.BeginTxFunc(
		ctx,
		s.pool,
		pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			q := sqlcgen.New(tx)

			rows, err := q.ListAlertRules(ctx, sqlcgen.ListAlertRulesParams{
				Actor: ruleActor(
					ctx,
				),
				Q:       search,
				Enabled: enabled,
				Limit:   limit,
				Offset:  offset,
			})
			if err != nil {
				return fmt.Errorf("list alert rules: %w", err)
			}

			ids := make([]int32, len(rows))
			for i, row := range rows {
				ids[i] = row.AlertRule.RecipientID
			}

			issues, err := shareddelivery.RecipientIssues(ctx, q, ids)
			if err != nil {
				return err
			}

			items = make([]Rule, 0, len(rows))
			for _, row := range rows {
				item := mapRule(
					row.AlertRule,
					row.RecipientPublicID,
					row.Mask,
					row.CanManage,
					row.OwnerMissing,
				)

				item.DeliveryIssue = issues[row.AlertRule.RecipientID]
				items = append(items, item)
			}

			total, err = q.CountAlertRules(ctx, sqlcgen.CountAlertRulesParams{
				Actor: ruleActor(ctx), Q: search, Enabled: enabled,
			})
			if err != nil {
				return fmt.Errorf("count alert rules: %w", err)
			}

			return nil
		},
	)

	return items, int(total), err
}

func (s *RuleStore) Get(ctx context.Context, id uuid.UUID) (Rule, error) {
	q := sqlcgen.New(s.pool)

	row, err := q.GetAlertRule(
		ctx,
		sqlcgen.GetAlertRuleParams{ID: dbRuleID(id), Actor: ruleActor(ctx)},
	)
	if err != nil {
		return Rule{}, ruleReadError(err)
	}

	result := mapRule(
		row.AlertRule,
		row.RecipientPublicID,
		row.Mask,
		row.CanManage,
		row.OwnerMissing,
	)

	err = result.loadIssue(ctx, q, row.AlertRule.RecipientID)

	return result, err
}

func (r *Rule) loadIssue(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) error {
	issues, err := shareddelivery.RecipientIssues(ctx, q, []int32{id})

	r.DeliveryIssue = issues[id]

	return err
}

func (s *RuleStore) Create(ctx context.Context, in RuleInput) (Rule, error) {
	return s.save(ctx, uuid.New(), nil, in)
}

func (s *RuleStore) Update(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	in RuleInput,
) (Rule, error) {
	return s.save(ctx, id, &revision, in)
}

func (s *RuleStore) Delete(ctx context.Context, id uuid.UUID) error {
	return s.mutate(
		ctx,
		RuleObjectType+".delete",
		id,
		func(q *sqlcgen.Queries, event *audit.Event) error {
			row, err := lockVisibleRule(ctx, q, id)
			if err != nil {
				return ruleReadError(err)
			}

			if !row.CanManage {
				return auth.ErrPermissionDenied
			}

			if err := q.DeleteAlertRule(ctx, row.AlertRule.ID); err != nil {
				return fmt.Errorf("delete alert rule: %w", err)
			}

			event.Details = map[string]any{
				"before": mapRule(
					row.AlertRule,
					row.RecipientPublicID,
					row.Mask,
					row.CanManage,
					row.OwnerMissing,
				),
				"after": nil,
			}

			return nil
		},
	)
}

func (s *RuleStore) save(
	ctx context.Context,
	id uuid.UUID,
	revision *int64,
	in RuleInput,
) (Rule, error) {
	action := RuleObjectType + ".create"
	if revision != nil {
		action = RuleObjectType + ".update"
	}

	var result Rule

	err := s.mutate(
		ctx,
		action,
		id,
		func(q *sqlcgen.Queries, event *audit.Event) error {
			var before *Rule

			if revision != nil {
				row, err := lockVisibleRule(ctx, q, id)
				if err != nil {
					return ruleReadError(err)
				}

				if row.AlertRule.Revision != *revision {
					return &models.VersionConflictError{
						Current: row.AlertRule.Revision,
					}
				}

				before = new(
					mapRule(
						row.AlertRule,
						row.RecipientPublicID,
						row.Mask,
						row.CanManage,
						row.OwnerMissing,
					),
				)
			}

			params, err := prepareRule(ctx, q, id, in)
			if err != nil {
				return err
			}

			if revision == nil {
				_, err = q.CreateAlertRule(ctx, params)
				if err == nil {
					err = q.SetDeliveryCreator(
						ctx,
						sqlcgen.SetDeliveryCreatorParams{
							ID:    params.ID,
							Actor: ruleActor(ctx),
						},
					)
				}
			} else {
				_, err = q.UpdateAlertRule(
					ctx,
					sqlcgen.UpdateAlertRuleParams(params),
				)
			}

			if err != nil {
				return fmt.Errorf("save alert rule: %w", err)
			}

			row, err := q.GetAlertRule(
				ctx,
				sqlcgen.GetAlertRuleParams{
					ID:    params.ID,
					Actor: ruleActor(ctx),
				},
			)
			if err != nil {
				return ruleReadError(err)
			}

			result = mapRule(
				row.AlertRule,
				row.RecipientPublicID,
				row.Mask,
				row.CanManage,
				row.OwnerMissing,
			)
			event.Details = map[string]any{"before": before, "after": result}

			return result.loadIssue(ctx, q, row.AlertRule.RecipientID)
		},
	)

	return result, err
}

func (s *RuleStore) mutate(
	ctx context.Context,
	action string,
	id uuid.UUID,
	change func(*sqlcgen.Queries, *audit.Event) error,
) error {
	event := audit.Event{
		Action: action, ObjectType: RuleObjectType,
		ObjectKey: id.String(), Result: audit.ResultSuccess,
	}
	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		if err := change(q, &event); err != nil {
			return err
		}

		return audit.Write(ctx, q, event)
	})

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok &&
		pgErr.Code == "23505" && pgErr.ConstraintName == "alert_rules_name_key" {
		err = ErrRuleNameConflict
	}

	switch {
	case errors.Is(err, auth.ErrPermissionDenied),
		errors.Is(err, auth.ErrInvalidCredentials),
		errors.Is(err, auth.ErrPasswordChangeRequired):
		event.Result = audit.ResultDenied
	default:
		if _, conflict := errors.AsType[*models.VersionConflictError](
			err,
		); !conflict &&
			!errors.Is(err, ErrRuleNameConflict) {
			return err
		}

		event.Result = audit.ResultConflict
	}

	event.Details = nil

	return audit.WriteStandalone(ctx, s.pool, s.log, event, err)
}

func mapRule(
	row sqlcgen.AlertRule,
	recipient pgtype.UUID,
	mask int32,
	manage, missing bool,
) Rule {
	return Rule{
		ID: uuid.UUID(
			row.ID.Bytes,
		),
		Actions:      auth.NewObjectActions(mask, manage),
		OwnerMissing: missing,
		Name:         row.Name,
		Enabled:      row.Enabled,
		Scope:        mapScope(row.ScopeKind, row.ScopeIds),
		Events:       row.Events,
		Recipient: uuid.UUID(
			recipient.Bytes,
		),
		CooldownMinutes: row.CooldownMinutes,
		Revision:        row.Revision,
	}
}

func mapScope(kind string, values []pgtype.UUID) Scope {
	ids := make([]uuid.UUID, len(values))
	for i, value := range values {
		ids[i] = uuid.UUID(value.Bytes)
	}

	return Scope{Kind: kind, IDs: ids}
}

func dbRuleID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func ruleReadError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	return fmt.Errorf("read alert rule: %w", err)
}

func ruleActor(ctx context.Context) pgtype.UUID {
	p, _ := auth.PrincipalFrom(ctx)

	return dbRuleID(p.AccountID)
}

func lockVisibleRule(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (sqlcgen.GetAlertRuleRow, error) {
	locked, err := q.LockAlertRule(ctx, dbRuleID(id))
	if err == nil {
		switch locked.AlertRule.ScopeKind {
		case reportScope:
			_, err = q.LockAlertScopeReports(ctx, locked.AlertRule.ScopeIds)
		case datasetScope:
			_, err = q.LockAlertScopeDatasets(ctx, locked.AlertRule.ScopeIds)
		}
	}

	if err != nil {
		return sqlcgen.GetAlertRuleRow{}, err
	}

	row, err := q.GetAlertRule(
		ctx,
		sqlcgen.GetAlertRuleParams{ID: dbRuleID(id), Actor: ruleActor(ctx)},
	)
	if err == nil && row.Mask&4 == 0 {
		err = auth.ErrPermissionDenied
	}

	return row, err
}
