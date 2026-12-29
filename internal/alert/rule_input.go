package alert

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/keys"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	ruleNotFound      = "not_found"
	requiredRuleField = "required"
	reportScope       = "reports"
	datasetScope      = "datasets"
	eventsPath        = "/events"
	scopeIDsPath      = "/scope/ids"
	ruleRecipientPath = "/recipient"
)

func prepareRule(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	in RuleInput,
) (sqlcgen.CreateAlertRuleParams, error) {
	var params sqlcgen.CreateAlertRuleParams

	if err := keys.Validate(in.Name); err != nil {
		return params, &RuleValidationError{
			"/name",
			"invalid_name",
			err.Error(),
		}
	}

	if in.Enabled == nil {
		return params, &RuleValidationError{
			"/enabled",
			requiredRuleField,
			"enabled is required",
		}
	}

	if err := validateEvents(in.Scope.Kind, in.Events); err != nil {
		return params, err
	}

	cooldown := int32(15)
	if in.CooldownMinutes != nil {
		cooldown = *in.CooldownMinutes
	}

	if cooldown < 1 || cooldown > 1440 {
		return params, &RuleValidationError{
			"/cooldown_minutes",
			"out_of_range",
			"cooldown_minutes must be between 1 and 1440",
		}
	}

	scopeIDs, err := validateScope(ctx, q, in.Scope)
	if err != nil {
		return params, err
	}

	recipientID, err := validateRecipient(ctx, q, in.Recipient)
	if err != nil {
		return params, err
	}

	return sqlcgen.CreateAlertRuleParams{
		ID: dbRuleID(id), Name: in.Name, Enabled: *in.Enabled,
		ScopeKind: in.Scope.Kind, ScopeIds: scopeIDs, Events: in.Events,
		RecipientID: recipientID, CooldownMinutes: cooldown,
	}, nil
}

func validateEvents(kind string, events []string) error {
	if len(events) == 0 {
		return &RuleValidationError{
			eventsPath,
			requiredRuleField,
			"at least one event is required",
		}
	}

	seen := make(map[string]bool, len(events))
	for _, event := range events {
		allowed := models.RunStatus(event).IsFailure() || event == recovered
		if kind == datasetScope {
			allowed = slices.Contains(
				[]string{
					"failed",
					recovered,
					"stale",
					"timeout",
					"quota",
					"schema_changed",
				},
				event,
			)
		}

		if !allowed {
			return &RuleValidationError{
				eventsPath,
				"invalid_event",
				"unknown alert event",
			}
		}

		if seen[event] {
			return &RuleValidationError{
				eventsPath,
				"duplicate_event",
				"events must be unique",
			}
		}

		seen[event] = true
	}

	return nil
}

func validateScope(
	ctx context.Context,
	q *sqlcgen.Queries,
	scope Scope,
) ([]pgtype.UUID, error) {
	var lookup func(context.Context, []pgtype.UUID) ([]pgtype.UUID, error)

	switch scope.Kind {
	case "all":
		if len(scope.IDs) != 0 {
			return nil, &RuleValidationError{
				scopeIDsPath,
				"unexpected_ids",
				"all scope has no IDs",
			}
		}

		allowed, err := q.AlertScopeVisible(
			ctx,
			sqlcgen.AlertScopeVisibleParams{
				Actor: ruleActor(ctx),
				Kind:  scope.Kind,
				Ids:   []pgtype.UUID{},
			},
		)
		if err != nil {
			return nil, err
		}

		if !allowed {
			return nil, auth.ErrPermissionDenied
		}

		return []pgtype.UUID{}, nil

	case datasetScope:
		lookup = q.LockAlertScopeDatasets
	case reportScope:
		lookup = q.LockAlertScopeReports
	case "groups":
		lookup = q.LockAccessGroupIDs
	default:
		return nil, &RuleValidationError{
			"/scope/kind",
			"invalid_scope",
			"unknown alert scope",
		}
	}

	if len(scope.IDs) == 0 {
		return nil, &RuleValidationError{
			scopeIDsPath,
			requiredRuleField,
			"scope IDs are required",
		}
	}

	seen := make(map[uuid.UUID]bool, len(scope.IDs))
	ids := make([]pgtype.UUID, len(scope.IDs))

	for i, id := range scope.IDs {
		if id == uuid.Nil || seen[id] {
			return nil, &RuleValidationError{
				scopeIDsPath,
				"invalid_ids",
				"scope IDs must be nonzero and unique",
			}
		}

		seen[id] = true
		ids[i] = dbRuleID(id)
	}

	found, err := lookup(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("resolve alert scope: %w", err)
	}

	if len(found) == len(ids) {
		visible, err := q.AlertScopeVisible(
			ctx,
			sqlcgen.AlertScopeVisibleParams{
				Actor: ruleActor(ctx),
				Kind:  scope.Kind,
				Ids:   ids,
			},
		)
		if err != nil {
			return nil, fmt.Errorf("check alert scope: %w", err)
		}

		if !visible {
			found = nil
		}
	}

	if len(found) != len(ids) {
		return nil, &RuleValidationError{
			scopeIDsPath,
			ruleNotFound,
			"some scope IDs do not exist",
		}
	}

	return ids, nil
}

func validateRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (int32, error) {
	if id == uuid.Nil {
		return 0, &RuleValidationError{
			ruleRecipientPath,
			requiredRuleField,
			"recipient is required",
		}
	}

	publicID := dbRuleID(id)

	// PUT получателя проверяет ссылки на правила под этой же блокировкой.
	if _, err := q.LockRecipient(ctx, publicID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, &RuleValidationError{
				ruleRecipientPath,
				ruleNotFound,
				"recipient does not exist",
			}
		}

		return 0, fmt.Errorf("lock alert recipient: %w", err)
	}

	allowed, err := q.CheckDeliveryUse(
		ctx,
		sqlcgen.CheckDeliveryUseParams{ID: publicID, Actor: ruleActor(ctx)},
	)
	if err != nil {
		return 0, err
	}

	if !allowed {
		return 0, &RuleValidationError{
			ruleRecipientPath,
			ruleNotFound,
			"recipient does not exist",
		}
	}

	recipient, err := q.FindAlertRecipient(ctx, publicID)
	if err != nil {
		return 0, fmt.Errorf("read alert recipient: %w", err)
	}

	if recipient.Type != nil {
		switch *recipient.Type {
		case models.TelegramRecipient,
			models.MaxRecipient,
			models.EmailRecipient:
			return recipient.ID, nil
		}
	}

	return 0, &RuleValidationError{
		ruleRecipientPath,
		"invalid_type",
		"recipient type must be tg, max or email",
	}
}
