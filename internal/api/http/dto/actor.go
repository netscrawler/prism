package dto

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type UpdateActor struct {
	ID    *uuid.UUID `json:"id"`
	Login string     `json:"login"`
}

func UpdateActorFrom(id pgtype.UUID, login string) UpdateActor {
	actor := UpdateActor{Login: login}
	if id.Valid {
		actor.ID = new(uuid.UUID(id.Bytes))
	}

	return actor
}
