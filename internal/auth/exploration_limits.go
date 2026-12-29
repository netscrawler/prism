package auth

import (
	"context"
	"encoding/json/v2"
	"errors"
	"math"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// LimitSettings задаёт все лимиты исследования и частичные исключения.
type LimitSettings struct {
	Global map[string]int64  `json:"global"`
	Groups []LimitAssignment `json:"groups"`
	Users  []LimitAssignment `json:"users"`
}

// LimitAssignment переопределяет только перечисленные поля для группы или учётки.
type LimitAssignment struct {
	ID     string           `json:"id"`
	Limits map[string]int64 `json:"limits"`
}

// ExplorationLimits управляет настройками ресурсов исследования.
type ExplorationLimits struct{ pool SessionDB }

func NewExplorationLimits(pool SessionDB) *ExplorationLimits {
	return &ExplorationLimits{pool: pool}
}

const (
	maxExactBytes = 1<<53 - 1
)

var limitMax = map[string]int64{
	"query_seconds":     math.MaxInt32,
	"parallel_queries":  math.MaxInt32,
	"memory_bytes":      maxExactBytes,
	"temp_bytes":        maxExactBytes,
	"file_bytes":        maxExactBytes,
	"rows":              math.MaxInt32,
	"retention_seconds": math.MaxInt32,
	"sessions":          math.MaxInt32,
}

func validLimits(values map[string]int64) bool {
	for name, value := range values {
		if value < 1 || value > limitMax[name] {
			return false
		}
	}

	return len(values) > 0
}

func assignmentIDs(
	field string,
	items []LimitAssignment,
) ([]pgtype.UUID, error) {
	if items == nil {
		return nil, invalidFieldErr(
			field,
			"required",
			"assignment list is required",
		)
	}

	ids := make([]pgtype.UUID, 0, len(items))
	seen := make(map[uuid.UUID]bool, len(items))

	for _, item := range items {
		id, err := uuid.Parse(item.ID)
		if len(item.ID) != 36 || err != nil || id == uuid.Nil || seen[id] ||
			!validLimits(item.Limits) {
			return nil, invalidFieldErr(
				field,
				"invalid",
				"each assignment needs a unique ID and valid limits",
			)
		}

		seen[id] = true
		ids = append(ids, pgtype.UUID{Bytes: id, Valid: true})
	}

	return ids, nil
}

// Get возвращает настройки администратору. Отпечаток учитывает и каскадные удаления.
func (s *ExplorationLimits) Get(
	ctx context.Context,
) (LimitSettings, int64, error) {
	return readLimitSettings(ctx, sqlcgen.New(s.pool))
}

func readLimitSettings(
	ctx context.Context,
	q *sqlcgen.Queries,
) (LimitSettings, int64, error) {
	actor, ok := PrincipalFrom(ctx)
	if !ok {
		return LimitSettings{}, 0, ErrInvalidCredentials
	}

	raw, err := q.GetExplorationLimits(
		ctx,
		pgtype.UUID{Bytes: actor.AccountID, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LimitSettings{}, 0, ErrPermissionDenied
	}

	if err != nil {
		return LimitSettings{}, 0, err
	}

	var settings LimitSettings

	if err := json.Unmarshal(raw, &settings); err != nil {
		return LimitSettings{}, 0, err
	}

	return settings, impactRevision(raw), nil
}

// Save заменяет весь документ вместе с назначениями и аудитом.
func (s *ExplorationLimits) Save(
	ctx context.Context,
	revision int64,
	input LimitSettings,
) (LimitSettings, int64, error) {
	var (
		saved LimitSettings
		next  int64
	)

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		// Для блокировок нужны ID, но конфликт версии имеет приоритет над ошибками полей.
		users, userErr := assignmentIDs("users", input.Users)
		groups, groupErr := assignmentIDs("groups", input.Groups)

		if err := lockLimitSettings(ctx, q, users, groups); err != nil {
			return err
		}

		_, current, err := readLimitSettings(ctx, q)
		if err != nil {
			return err
		}

		if current != revision {
			return &models.VersionConflictError{Current: current}
		}

		if userErr != nil {
			return userErr
		}

		if groupErr != nil {
			return groupErr
		}

		if writeErr := replaceLimitSettings(ctx, q, input); writeErr != nil {
			return writeErr
		}

		saved, next, err = readLimitSettings(ctx, q)

		return err
	})
	if err != nil {
		return LimitSettings{}, 0, err
	}

	return saved, next, nil
}

func lockLimitSettings(
	ctx context.Context,
	q *sqlcgen.Queries,
	users, groups []pgtype.UUID,
) error {
	actor, ok := PrincipalFrom(ctx)
	if !ok {
		return ErrInvalidCredentials
	}

	if !HasPerm(actor, PermUsersManage) {
		return ErrPermissionDenied
	}

	// После сериализации PUT берём учётки и группы в порядке удаления группы.
	if err := q.LockExplorationLimits(ctx); err != nil {
		return err
	}

	users = append(
		users,
		pgtype.UUID{Bytes: actor.AccountID, Valid: true},
	)
	if err := q.LockExplorationLimitAccounts(ctx, users); err != nil {
		return err
	}

	if err := CheckMutationPermission(ctx, q, PermUsersManage); err != nil {
		return err
	}

	return q.LockExplorationLimitGroups(ctx, groups)
}

func replaceLimitSettings(
	ctx context.Context,
	q *sqlcgen.Queries,
	input LimitSettings,
) error {
	if len(input.Global) != len(limitMax) || !validLimits(input.Global) {
		return invalidFieldErr(
			"global",
			"invalid",
			"all eight positive limits are required",
		)
	}

	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}

	if err := q.ResetExplorationLimits(ctx, raw); err != nil {
		return err
	}

	if err := q.SetExplorationOverrides(ctx, raw); err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](
			err,
		); ok &&
			pgErr.Code == "23503" {
			field := "groups"
			if pgErr.ConstraintName == "exploration_limit_overrides_account_id_fkey" {
				field = "users"
			}

			return invalidFieldErr(field, "invalid", "unknown assignment ID")
		}

		return err
	}

	return audit.Write(ctx, q, audit.Event{
		Action:     "exploration_limits.update",
		ObjectType: "exploration_limits",
		ObjectKey:  "global",
		Result:     audit.ResultSuccess,
		Details: map[string]any{
			"groups": len(input.Groups),
			"users":  len(input.Users),
		},
	})
}

// EffectiveLimits содержит ограничения выполняющей запрос учётки.
type EffectiveLimits struct {
	QuerySeconds     int64
	ParallelQueries  int64
	MemoryBytes      int64
	TempBytes        int64
	FileBytes        int64
	Rows             int64
	RetentionSeconds int64
	Sessions         int64
}

// Effective читает лимиты и состав групп одним снимком. При ошибке выполнение запрещено.
func (s *ExplorationLimits) Effective(
	ctx context.Context,
	accountID uuid.UUID,
) (EffectiveLimits, error) {
	raw, err := sqlcgen.New(s.pool).
		EffectiveExplorationLimits(ctx, pgtype.UUID{Bytes: accountID, Valid: true})
	if err != nil {
		return EffectiveLimits{}, err
	}

	var values map[string]int64

	if err := json.Unmarshal(raw, &values); err != nil {
		return EffectiveLimits{}, err
	}

	if len(values) != len(limitMax) || !validLimits(values) {
		return EffectiveLimits{}, errors.New(
			"invalid effective exploration limits",
		)
	}

	return EffectiveLimits{
		QuerySeconds:     values["query_seconds"],
		ParallelQueries:  values["parallel_queries"],
		MemoryBytes:      values["memory_bytes"],
		TempBytes:        values["temp_bytes"],
		FileBytes:        values["file_bytes"],
		Rows:             values["rows"],
		RetentionSeconds: values["retention_seconds"],
		Sessions:         values["sessions"],
	}, nil
}
