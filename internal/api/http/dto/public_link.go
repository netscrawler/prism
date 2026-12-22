package dto

import (
	"encoding/json/jsontext"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type PublicLinkRequest struct {
	Confirm   bool           `json:"confirm"`
	ExpiresAt jsontext.Value `json:"expires_at"`
}

type PublicLinkItem struct {
	ID          pgtype.UUID        `json:"id"`
	AuthorID    pgtype.UUID        `json:"author_id"`
	AuthorLogin *string            `json:"author_login"`
	CreatedAt   pgtype.Timestamptz `json:"created_at"`
	ExpiresAt   pgtype.Timestamptz `json:"expires_at"`
	RevokedAt   pgtype.Timestamptz `json:"revoked_at"`
	Status      string             `json:"status"`
}

type PublicLinkList struct {
	Items []PublicLinkItem `json:"items"`
}

type PublicLinkDownload struct {
	Format string `json:"format"`
	URL    string `json:"url"`
}

type CreatedPublicLink struct {
	ID        uuid.UUID            `json:"id"`
	URL       string               `json:"url"`
	Downloads []PublicLinkDownload `json:"downloads"`
}
