package exploration

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Summary struct {
	ID      uuid.UUID `json:"id"`
	OwnerID uuid.UUID `json:"owner_id"`
	Version int64     `json:"version"`
	Name    string    `json:"name"`
	Level   string    `json:"level"`
}

type CatalogPage struct {
	Items []Summary `json:"items"`
	Total int64     `json:"total"`
}

func (s Storage) List(
	ctx context.Context,
	actor uuid.UUID,
	limit, offset int32,
) (CatalogPage, error) {
	row, err := sqlcgen.New(s.Pool).
		ListExplorations(ctx, sqlcgen.ListExplorationsParams{
			Actor: pgID(actor), PageLimit: limit, PageOffset: offset,
		})
	if err != nil {
		return CatalogPage{}, err
	}

	page := CatalogPage{Total: row.Total}

	err = json.Unmarshal(row.Items, &page.Items)

	return page, err
}

type CommentInput struct {
	TabID  string `json:"tab_id"`
	StepID string `json:"step_id,omitempty"` // Пустой идентификатор означает результат вкладки.
	Text   string `json:"text"`
}

type Comment struct {
	CommentInput

	ID        uuid.UUID  `json:"id"`
	AuthorID  *uuid.UUID `json:"author_id"`
	CreatedAt time.Time  `json:"created_at"`
}

type CommentPage struct {
	Items []Comment `json:"items"`
	Total int64     `json:"total"`
}

func (s Storage) Comments(
	ctx context.Context,
	actor, id uuid.UUID,
	version int64,
	limit, offset int32,
) (CommentPage, error) {
	row, err := sqlcgen.New(s.Pool).
		ListExplorationComments(ctx, sqlcgen.ListExplorationCommentsParams{
			Actor: pgID(
				actor,
			),
			ID:         pgID(id),
			Version:    version,
			PageLimit:  limit,
			PageOffset: offset,
		})
	if err != nil {
		return CommentPage{}, err
	}

	page := CommentPage{Total: row.Total}

	err = json.Unmarshal(row.Items, &page.Items)

	return page, err
}

func (input CommentInput) valid(raw json.RawMessage) bool {
	if strings.TrimSpace(input.Text) == "" ||
		strings.ContainsRune(input.Text, 0) ||
		utf8.RuneCountInString(input.Text) > 4000 {
		return false
	}

	var doc dsl.Exploration

	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}

	for _, tab := range doc.Tabs {
		if tab.ID == input.TabID {
			return input.StepID == "" ||
				slices.ContainsFunc(
					tab.Steps,
					func(step dsl.ExplorationStep) bool { return step.ID == input.StepID },
				)
		}
	}

	return false
}

func (s Storage) AddComment(
	ctx context.Context,
	actor, id uuid.UUID,
	version int64,
	input CommentInput,
) (Comment, error) {
	comment := Comment{ID: uuid.New(), AuthorID: &actor, CommentInput: input}
	err := db.ExecTx(ctx, s.Pool, func(q *sqlcgen.Queries) error {
		if err := lockActor(ctx, q, actor); err != nil {
			return err
		}

		if _, err := q.LockExploration(ctx, pgID(id)); err != nil {
			return err
		}

		doc, err := readDocument(ctx, q, actor, id, version)
		if err != nil {
			return err
		}

		if doc.Level != "edit" && doc.Level != "manage" {
			return pgx.ErrNoRows
		}

		if version <= 0 || !input.valid(doc.Document) {
			return ErrInvalidDocument
		}

		created, err := q.InsertExplorationComment(
			ctx,
			sqlcgen.InsertExplorationCommentParams{
				ID: pgID(
					comment.ID,
				),
				ExplorationID: pgID(id),
				Version:       version,
				AuthorID:      pgID(actor),
				TabID:         input.TabID,
				StepID:        input.StepID,
				Text:          input.Text,
			},
		)
		if err != nil {
			return err
		}

		comment.CreatedAt = created.Time

		return logChange(ctx, q, "exploration.comment", id)
	})

	return comment, err
}
