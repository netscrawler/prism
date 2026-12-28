package db_test

import (
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestDatasetDraft(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	q := sqlcgen.New(pool)
	owner := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	other := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	create := sqlcgen.CreateDatasetDraftParams{
		ID:          id,
		OwnerID:     owner,
		Name:        "Заказы",
		Description: "По регионам",
		Draft: []byte(
			`{"schema_version":2,"parameters":[{"name":"region","type":"string"}],
			"nodes":[{"id":"orders","component":"src.postgres","connection":"db","properties":{"query":"select 1"}}],
			"outputs":[{"node":"orders","table":"orders"}],"x-ui":{"zoom":1}}`,
		),
	}
	_, err := q.CreateDatasetDraft(ctx, create)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	_, err = pool.Exec(
		ctx,
		`insert into accounts(id, login, role, source) values
		($1, 'owner', 'editor', 'local'), ($2, 'other', 'editor', 'local')`,
		owner,
		other,
	)
	require.NoError(t, err)

	revision, err := q.CreateDatasetDraft(ctx, create)
	require.NoError(t, err)
	require.Equal(t, int64(1), revision)

	read := sqlcgen.GetDatasetDraftParams{ID: id, OwnerID: owner}
	foreign := sqlcgen.GetDatasetDraftParams{ID: id, OwnerID: other}

	_, err = q.GetDatasetDraft(ctx, foreign)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	edit := sqlcgen.UpdateDatasetDraftParams{
		ID:          id,
		OwnerID:     other,
		Revision:    revision,
		Name:        "Продажи",
		Description: "По дням",
		Draft:       []byte(`{"schema_version":2,"nodes":[]}`),
	}

	_, err = q.UpdateDatasetDraft(ctx, edit)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	got, err := q.GetDatasetDraft(ctx, read)
	require.NoError(t, err)
	require.Equal(t, sqlcgen.Dataset{
		ID:          id,
		OwnerID:     owner,
		Revision:    1,
		Name:        create.Name,
		Description: create.Description,
		Draft:       create.Draft,
	}, got)

	edit.OwnerID = owner
	revision, err = q.UpdateDatasetDraft(ctx, edit)
	require.NoError(t, err)
	require.Equal(t, int64(2), revision)

	stale := edit

	stale.Name, stale.Description, stale.Draft = create.Name, create.Description, create.Draft
	_, err = q.UpdateDatasetDraft(ctx, stale)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	got, err = q.GetDatasetDraft(ctx, read)
	require.NoError(t, err)
	require.Equal(t, sqlcgen.Dataset{
		ID:          id,
		OwnerID:     owner,
		Revision:    2,
		Name:        edit.Name,
		Description: edit.Description,
		Draft:       edit.Draft,
	}, got)

	_, err = pool.Exec(ctx, "delete from accounts where id = $1", owner)
	require.NoError(t, err)

	var unowned bool

	err = pool.QueryRow(ctx, "select owner_id is null from datasets where id = $1", id).
		Scan(&unowned)
	require.NoError(t, err)
	require.True(t, unowned)

	_, err = q.GetDatasetDraft(ctx, foreign)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}
