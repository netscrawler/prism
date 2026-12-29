package exploration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	copyAction   = "exploration.copy"
	updateAction = "exploration.update"
)

var ErrInvalidDocument = errors.New("invalid exploration document or grants")

// Storage хранит конфигурацию независимо от сессий и снимков выполнения.
type Storage struct{ Pool *pgxpool.Pool }

// Document возвращает выбранную версию с текущими правами.
type Document struct {
	ID       uuid.UUID       `json:"id"`
	OwnerID  uuid.UUID       `json:"owner_id"`
	Version  int64           `json:"version"`
	Level    string          `json:"level"`
	Document json.RawMessage `json:"document"`
	Revision int64           `json:"-"`
}

type Version struct {
	Version   int64      `json:"version"`
	AuthorID  *uuid.UUID `json:"author_id"`
	CreatedAt string     `json:"created_at"`
}

func pgID(
	id uuid.UUID,
) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func (s Storage) Draft(
	ctx context.Context,
	actor uuid.UUID,
) (json.RawMessage, int64, error) {
	row, err := sqlcgen.New(s.Pool).GetExplorationDraft(ctx, pgID(actor))
	if errors.Is(err, pgx.ErrNoRows) {
		return json.RawMessage("null"), 1, nil
	}

	return row.Document, row.Revision, err
}

func lockActor(ctx context.Context, q *sqlcgen.Queries, actor uuid.UUID) error {
	principal, err := auth.MutationPrincipal(ctx, q)
	if err != nil {
		return err
	}

	if principal.AccountID != actor {
		return auth.ErrInvalidCredentials
	}

	return nil
}

func (s Storage) SaveDraft(
	ctx context.Context,
	actor uuid.UUID,
	rev int64,
	doc json.RawMessage,
) (int64, error) {
	err := db.ExecTx(ctx, s.Pool, func(q *sqlcgen.Queries) error {
		if err := lockActor(ctx, q, actor); err != nil {
			return err
		}

		if _, result := dsl.ValidateExploration(doc); !result.Valid {
			current, readErr := q.ExplorationDraftRevision(ctx, pgID(actor))
			if readErr != nil {
				return readErr
			}

			if rev != current {
				return &models.VersionConflictError{Current: current}
			}

			return ErrInvalidDocument
		}

		_, err := q.SaveExplorationDraft(
			ctx,
			sqlcgen.SaveExplorationDraftParams{
				AccountID: pgID(actor),
				Revision:  rev,
				Document:  doc,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			current, readErr := q.ExplorationDraftRevision(ctx, pgID(actor))
			if readErr != nil {
				return readErr
			}

			return &models.VersionConflictError{Current: current}
		}

		if err != nil {
			return err
		}

		return logChange(ctx, q, "exploration.draft", actor)
	})

	return rev + 1, err
}

func (s Storage) Read(
	ctx context.Context,
	actor, id uuid.UUID,
	version int64,
) (Document, error) {
	return readDocument(ctx, sqlcgen.New(s.Pool), actor, id, version)
}

func readDocument(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor, id uuid.UUID,
	version int64,
) (Document, error) {
	row, err := q.GetExploration(
		ctx,
		sqlcgen.GetExplorationParams{
			Actor:   pgID(actor),
			ID:      pgID(id),
			Version: version,
		},
	)
	if err != nil {
		return Document{}, err
	}

	return Document{
		ID:       id,
		OwnerID:  row.OwnerID.Bytes,
		Version:  row.Version,
		Level:    row.Level,
		Document: row.Document,
		Revision: row.Revision,
	}, nil
}

type VersionPage struct {
	Items []Version `json:"items"`
	Total int64     `json:"total"`
}

func (s Storage) Versions(
	ctx context.Context,
	actor, id uuid.UUID,
	limit, offset int32,
) (VersionPage, error) {
	row, err := sqlcgen.New(s.Pool).
		ListExplorationVersions(ctx, sqlcgen.ListExplorationVersionsParams{Actor: pgID(actor), ID: pgID(id), PageLimit: limit, PageOffset: offset})
	if err != nil {
		return VersionPage{}, err
	}

	page := VersionPage{Total: row.Total}

	err = json.Unmarshal(row.Items, &page.Items)

	return page, err
}

func (s Storage) Create(
	ctx context.Context,
	actor uuid.UUID,
	doc json.RawMessage,
) (Document, error) {
	return s.write(ctx, actor, uuid.New(), 0, doc, "exploration.create")
}

func (s Storage) Copy(
	ctx context.Context,
	actor, id uuid.UUID,
) (Document, error) {
	return s.write(ctx, actor, id, 0, nil, copyAction)
}

func (s Storage) Save(
	ctx context.Context,
	actor, id uuid.UUID,
	rev int64,
	doc json.RawMessage,
) (Document, error) {
	return s.write(ctx, actor, id, rev, doc, updateAction)
}

func (s Storage) write(
	ctx context.Context,
	actor, id uuid.UUID,
	rev int64,
	doc json.RawMessage,
	action string,
) (Document, error) {
	var saved Document

	err := db.ExecTx(ctx, s.Pool, func(q *sqlcgen.Queries) error {
		if err := lockActor(ctx, q, actor); err != nil {
			return err
		}

		if action == copyAction {
			if _, err := q.LockExploration(ctx, pgID(id)); err != nil {
				return err
			}

			source, err := readDocument(ctx, q, actor, id, 0)
			if err != nil {
				return err
			}

			doc = source.Document
			id = uuid.New()
		}

		parsed, result := dsl.ValidateExploration(doc)
		if !result.Valid || parsed.Name == nil ||
			strings.TrimSpace(*parsed.Name) == "" ||
			strings.ContainsRune(*parsed.Name, 0) {
			return ErrInvalidDocument
		}

		version := int64(1)

		var err error

		if action == updateAction {
			version, err = advance(
				ctx,
				q,
				actor,
				id,
				rev,
				sqlcgen.ExplorationLevelEdit,
			)
		} else {
			err = q.CreateExploration(
				ctx,
				sqlcgen.CreateExplorationParams{
					ID:      pgID(id),
					OwnerID: pgID(actor),
				},
			)
		}

		if err != nil {
			return err
		}

		if insertErr := q.InsertExplorationVersion(
			ctx,
			sqlcgen.InsertExplorationVersionParams{
				ExplorationID: pgID(id),
				Version:       version,
				Document:      doc,
				AuthorID:      pgID(actor),
				Name:          *parsed.Name,
			},
		); insertErr != nil {
			return insertErr
		}

		if auditErr := logChange(ctx, q, action, id); auditErr != nil {
			return auditErr
		}

		saved, err = readDocument(ctx, q, actor, id, 0)

		return err
	})

	return saved, err
}

func logChange(
	ctx context.Context,
	q *sqlcgen.Queries,
	action string,
	id uuid.UUID,
) error {
	return audit.Write(
		ctx,
		q,
		audit.Event{
			Action:     action,
			ObjectType: "exploration",
			ObjectKey:  id.String(),
			Result:     audit.ResultSuccess,
		},
	)
}
