package auth

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrGroupImpactChanged требует нового подтверждения изменившегося снимка.
	ErrGroupImpactChanged = errors.New("group removal impact changed")
	// ErrGroupInUse запрещает удаление группы из охвата правила оповещений.
	ErrGroupInUse = errors.New("group referenced by alert scope")
)

// GroupRemovalImpact описывает сохранённые назначения перед удалением группы.
type GroupRemovalImpact struct {
	Name        string            `json:"name"`
	MemberCount int               `json:"member_count"`
	Assignments []GroupAssignment `json:"assignments"`
	Blocked     bool              `json:"blocked"`
	Revision    int64             `json:"-"`
}

// GroupAssignment содержит только открытые поля связи и последствия для доступа к отчёту.
type GroupAssignment struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name,omitempty"`
	Lost     []string `json:"lost,omitzero"`
	Retained []string `json:"retained,omitzero"`
}

// RemovalImpact возвращает тот же снимок, который Delete сверяет под блокировками.
func (g *Groups) RemovalImpact(
	ctx context.Context,
	id uuid.UUID,
) (GroupRemovalImpact, error) {
	impact, _, err := groupImpact(
		ctx,
		sqlcgen.New(g.pool),
		pgtype.UUID{Bytes: id, Valid: true},
	)

	return impact, err
}

func groupImpact(
	ctx context.Context,
	q *sqlcgen.Queries,
	gid pgtype.UUID,
) (GroupRemovalImpact, []uuid.UUID, error) {
	actor, _ := PrincipalFrom(ctx)
	raw, err := q.GetGroupRemovalImpact(
		ctx,
		sqlcgen.GetGroupRemovalImpactParams{
			Actor: pgtype.UUID{
				Bytes: actor.AccountID,
				Valid: true,
			},
			GroupID: gid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return GroupRemovalImpact{}, nil, models.ErrNotFound
	}

	if err != nil {
		return GroupRemovalImpact{}, nil, fmt.Errorf(
			"read group removal impact: %w",
			err,
		)
	}

	var snapshot struct {
		GroupRemovalImpact

		Members []uuid.UUID `json:"members"`
	}

	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return GroupRemovalImpact{}, nil, fmt.Errorf(
			"decode group removal impact: %w",
			err,
		)
	}

	snapshot.Revision = impactRevision(raw)
	snapshot.MemberCount = len(snapshot.Members)

	for _, a := range snapshot.Assignments {
		if a.Kind == "alert_scope" {
			snapshot.Blocked = true

			break
		}
	}

	return snapshot.GroupRemovalImpact, snapshot.Members, nil
}

// impactRevision укладывает отпечаток снимка в положительную ревизию HTTP ETag.
func impactRevision(raw []byte) int64 {
	sum := sha256.Sum256(raw)

	return max(1, int64(binary.BigEndian.Uint64(sum[:8])&math.MaxInt64))
}
