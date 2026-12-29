package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"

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
		Kind  string          `json:"kind"`
		Panel *PanelCondition `json:"panel,omitempty"`
		IDs   []uuid.UUID     `json:"ids"`
	}

	// PanelCondition задаёт проверку значений одной колонки опубликованной панели.
	PanelCondition struct {
		ID              string    `json:"id"`
		Column          string    `json:"column"`
		Operator        string    `json:"operator"`
		Threshold       *float64  `json:"threshold"`
		DurationMinutes *int32    `json:"duration_minutes"`
		CronID          uuid.UUID `json:"cron_id"`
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
		validateColumn ColumnValidator
		pool           *pgxpool.Pool
		log            *slog.Logger
	}
)

func (e *RuleValidationError) Error() string { return e.Message }

// ColumnValidator проверяет колонку и возвращает проверку актуальности публикации.
type ColumnValidator func(context.Context, uuid.UUID, string, string) (func(*sqlcgen.Queries) error, error)

// NewRuleStore создаёт хранилище правил алертов.
func NewRuleStore(
	pool *pgxpool.Pool,
	log *slog.Logger,
	validate ColumnValidator,
) *RuleStore {
	return &RuleStore{pool: pool, log: log, validateColumn: validate}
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
				item, mapErr := mapRule(sqlcgen.GetAlertRuleRow(row))
				if mapErr != nil {
					return mapErr
				}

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

	result, err := mapRule(row)
	if err != nil {
		return Rule{}, err
	}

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

			if err = q.DeleteAlertRule(ctx, row.AlertRule.ID); err != nil {
				return fmt.Errorf("delete alert rule: %w", err)
			}

			before, err := mapRule(row)
			if err != nil {
				return err
			}

			event.Details = map[string]any{
				"before": before,
				"after":  nil,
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

	recheck, columnErr := s.checkColumn(ctx, id, revision, in)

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

				previous, err := mapRule(row)
				if err != nil {
					return err
				}

				before = &previous
			}

			params, err := prepareRule(ctx, q, id, in, before)
			if err != nil {
				return err
			}

			if in.Scope.Kind == panelScope && !in.stopsPanel(before) {
				if columnErr != nil {
					return columnErr
				}

				if checkErr := recheck(q); checkErr != nil {
					return checkErr
				}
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

			result, err = mapRule(row)
			if err != nil {
				return err
			}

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

func mapRule(data sqlcgen.GetAlertRuleRow) (Rule, error) {
	row := data.AlertRule
	scope := Scope{
		Kind: row.ScopeKind,
		IDs:  make([]uuid.UUID, len(row.ScopeIds)),
	}

	for i, value := range row.ScopeIds {
		scope.IDs[i] = uuid.UUID(value.Bytes)
	}

	if row.Panel != nil {
		if err := json.Unmarshal(row.Panel, &scope.Panel); err != nil {
			return Rule{}, fmt.Errorf("read panel condition: %w", err)
		}
	}

	return Rule{
		ID:              uuid.UUID(row.ID.Bytes),
		Actions:         auth.NewObjectActions(data.Mask, data.CanManage),
		OwnerMissing:    data.OwnerMissing,
		Name:            row.Name,
		Enabled:         row.Enabled,
		Scope:           scope,
		Events:          row.Events,
		Recipient:       uuid.UUID(data.RecipientPublicID.Bytes),
		CooldownMinutes: row.CooldownMinutes,
		Revision:        row.Revision,
	}, nil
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

// Для остановки с прежним охватом источник и расписание могут быть недоступны.
func (in RuleInput) stopsPanel(before *Rule) bool {
	return in.Scope.Kind == panelScope && in.Enabled != nil && !*in.Enabled &&
		before != nil &&
		reflect.DeepEqual(before.Scope, in.Scope)
}

//nolint:nilnil // Для другого охвата или остановки нет проверки публикации.
func (s *RuleStore) checkColumn(
	ctx context.Context,
	id uuid.UUID,
	revision *int64,
	in RuleInput,
) (func(*sqlcgen.Queries) error, error) {
	panel := in.Scope.Panel
	if in.Scope.Kind != panelScope || panel == nil || len(in.Scope.IDs) != 1 {
		return nil, nil
	}

	if revision != nil && in.Enabled != nil && !*in.Enabled {
		previous, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}

		if previous.Revision == *revision && in.stopsPanel(&previous) {
			return nil, nil
		}
	}

	return s.validateColumn(ctx, in.Scope.IDs[0], panel.ID, panel.Column)
}
