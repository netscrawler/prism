package store

import (
	"testing"

	"prism/internal/dataset"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetRegistration(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := postgresReportPool(t)
	q := sqlcgen.New(pool)
	a, b, consumer := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into datasets(id,name,description,draft) values
		($1,'A','','{}'), ($2,'B','','{}')`,
		a,
		b,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into dataset_versions(dataset_id,version,name,description,definition) values
		($1,1,'A','','{}'),
		($2,1,'B','',json_build_object('nodes',json_build_array(json_build_object(
			'component','src.dataset','properties',json_build_object('dataset_id',$1::uuid))))),
		($2,2,'B','','{}')`,
		a,
		b,
	)
	require.NoError(t, err)

	replace := func(kind string, sources ...dataset.Source) error {
		return db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
			return ReplaceDatasetSources(ctx, tx, kind, consumer, sources)
		})
	}
	inUse := func(id uuid.UUID, want bool) {
		t.Helper()

		got, queryErr := q.DatasetInUse(
			ctx,
			pgtype.UUID{Bytes: id, Valid: true},
		)
		require.NoError(t, queryErr)
		require.Equal(t, want, got)
	}
	pinned := dataset.Source{ID: b, Version: new(1)}
	latest := dataset.Source{ID: b}

	inUse(a, false)
	require.NoError(t, replace("report", pinned, pinned))
	require.NoError(t, replace("dashboard", latest))
	inUse(a, true)

	require.ErrorIs(
		t,
		replace("report", dataset.Source{ID: uuid.New()}),
		models.ErrNotFound,
	)
	inUse(a, true)

	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	require.NoError(
		t,
		ReplaceDatasetSources(ctx, sqlcgen.New(tx), "report", consumer, nil),
	)
	require.NoError(t, tx.Rollback(ctx))
	inUse(a, true)

	require.NoError(t, replace("report"))
	inUse(a, false)
	inUse(b, true)
	require.NoError(
		t,
		q.ArchiveDataset(ctx, pgtype.UUID{Bytes: a, Valid: true}),
	)
	require.ErrorIs(t, replace("dashboard", pinned), models.ErrNotFound)
	require.ErrorIs(
		t,
		replace("dashboard", dataset.Source{ID: a}),
		models.ErrNotFound,
	)
	inUse(b, true)
	require.NoError(t, replace("dashboard"))
	inUse(b, false)
}
