package exploration

import (
	"context"
	"encoding/json"
	"slices"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type Grants struct {
	Users  []Grant `json:"users"`
	Groups []Grant `json:"groups"`
}
type Grant struct {
	ID    string `json:"id"`
	Level string `json:"level"`
}

// WriteRevision проверяет видимость до разбора If-Match. Запись повторяет проверку под блокировкой.
func (s Storage) WriteRevision(
	ctx context.Context,
	actor, id uuid.UUID,
	manage bool,
) (int64, error) {
	required := sqlcgen.ExplorationLevelEdit
	if manage {
		required = sqlcgen.ExplorationLevelManage
	}

	return sqlcgen.New(s.Pool).
		CheckExplorationAccess(ctx, sqlcgen.CheckExplorationAccessParams{Actor: pgID(actor), ID: pgID(id), Required: required})
}

// CheckExecute не заменяет проверку права на источник.
func (s Storage) CheckExecute(ctx context.Context, actor, id uuid.UUID) error {
	_, err := sqlcgen.New(s.Pool).
		CheckExplorationAccess(ctx, sqlcgen.CheckExplorationAccessParams{Actor: pgID(actor), ID: pgID(id), Required: sqlcgen.ExplorationLevelExecute})

	return err
}

func (s Storage) Access(
	ctx context.Context,
	actor, id uuid.UUID,
) (Grants, int64, error) {
	row, err := sqlcgen.New(s.Pool).
		GetExplorationAccess(ctx, sqlcgen.GetExplorationAccessParams{Actor: pgID(actor), ID: pgID(id)})
	if err != nil {
		return Grants{}, 0, err
	}

	var grants Grants

	err = json.Unmarshal(row.Grants, &grants)

	return grants, row.Revision, err
}

func grantIDs(grants []Grant) ([]pgtype.UUID, error) {
	if grants == nil {
		return nil, ErrInvalidDocument
	}

	ids := make([]pgtype.UUID, 0, len(grants))
	seen := make(map[uuid.UUID]bool, len(grants))

	for _, g := range grants {
		id, err := uuid.Parse(g.ID)
		if len(g.ID) != 36 || err != nil || id == uuid.Nil || seen[id] {
			return nil, ErrInvalidDocument
		}

		switch sqlcgen.ExplorationLevel(g.Level) {
		case sqlcgen.ExplorationLevelView,
			sqlcgen.ExplorationLevelExecute,
			sqlcgen.ExplorationLevelEdit,
			sqlcgen.ExplorationLevelManage:
		default:
			return nil, ErrInvalidDocument
		}

		ids = append(ids, pgID(id))
		seen[id] = true
	}

	return ids, nil
}

func (s Storage) SetAccess(
	ctx context.Context,
	actor, id uuid.UUID,
	rev int64,
	g Grants,
) (int64, error) {
	users, err := grantIDs(g.Users)
	if err != nil {
		return 0, err
	}

	groups, err := grantIDs(g.Groups)
	if err != nil {
		return 0, err
	}

	txErr := db.ExecTx(ctx, s.Pool, func(q *sqlcgen.Queries) error {
		// Порядок блокировок совпадает с удалением группы.
		if !slices.Contains(users, pgID(actor)) {
			users = append(users, pgID(actor))
		}

		accounts, err := q.LockExplorationAccounts(ctx, users)
		if err != nil {
			return err
		}

		if lockErr := lockActor(ctx, q, actor); lockErr != nil {
			return lockErr
		}

		locked, err := q.LockAccessGroupIDs(ctx, groups)
		if err != nil {
			return err
		}

		if _, err = advance(
			ctx,
			q,
			actor,
			id,
			rev,
			sqlcgen.ExplorationLevelManage,
		); err != nil {
			return err
		}

		if len(locked) != len(groups) || len(accounts) != len(users) {
			return ErrInvalidDocument
		}

		if clearErr := q.ClearExplorationGrants(
			ctx,
			pgID(id),
		); clearErr != nil {
			return clearErr
		}

		input, err := json.Marshal(g)
		if err != nil {
			return err
		}

		if insertErr := q.InsertExplorationGrants(
			ctx,
			sqlcgen.InsertExplorationGrantsParams{ID: pgID(id), Input: input},
		); insertErr != nil {
			return insertErr
		}

		return logChange(ctx, q, "exploration.access", id)
	})

	return rev + 1, txErr
}

func advance(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor, id uuid.UUID,
	rev int64,
	required sqlcgen.ExplorationLevel,
) (int64, error) {
	if _, err := q.LockExploration(ctx, pgID(id)); err != nil {
		return 0, err
	}

	current, err := q.CheckExplorationAccess(
		ctx,
		sqlcgen.CheckExplorationAccessParams{
			Actor:    pgID(actor),
			ID:       pgID(id),
			Required: required,
		},
	)
	if err != nil {
		return 0, err
	}

	if rev != current {
		return 0, &models.VersionConflictError{Current: current}
	}

	var increment int64

	if required == sqlcgen.ExplorationLevelEdit {
		increment = 1
	}

	return q.AdvanceExploration(
		ctx,
		sqlcgen.AdvanceExplorationParams{ID: pgID(id), Increment: increment},
	)
}
