package service

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"prism/internal/connection"
	"prism/internal/models"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func testDatasetStorage(
	t *testing.T,
	check func(*testing.T, datasetQueryFixture),
) {
	t.Helper()
	t.Run("parquet", func(t *testing.T) { check(t, newDatasetQueryFixture(t)) })
	t.Run("postgres", func(t *testing.T) { check(t, externalFixture(t)) })
}

func externalFixture(t *testing.T) datasetQueryFixture {
	t.Helper()

	f := newDatasetQueryFixture(t)
	m := f.manager
	cfg := externalTestConfig(t)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	id, err := connection.NewStore(m.q, cipher).
		Insert(f.owner, connection.Postgres, "warehouse", cfg, connection.Actor{ID: accessActor(f.owner), Login: "owner"})
	require.NoError(t, err)

	m.snapshots.Connections, err = connection.NewProvider(f.owner, m.q, cipher)
	require.NoError(t, err)

	m.resultDir = ""

	f.exec(
		"insert into dataset_connections(dataset_id,connection_id,approved,write_approved) values($1,$2,false,true)",
		f.root,
		id,
	)

	publish := f.publish

	f.publish = func(id uuid.UUID, version int, graph string) {
		publish(
			id,
			version,
			strings.Replace(
				graph,
				"{",
				`{"storage_connection":"warehouse",`,
				1,
			),
		)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		rows, queryErr := m.pool.Query(
			ctx,
			"select file_id from dataset_results where dataset_id=$1",
			f.root,
		)
		require.NoError(t, queryErr)

		ids, collectErr := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		require.NoError(t, collectErr)

		for _, file := range ids {
			require.NoError(t, dropExternal(ctx, cfg, file))
		}
	})

	return f
}

func TestPostgresDatasetExternalStorage(t *testing.T) {
	f := externalFixture(t)
	m := f.manager
	q := DatasetQuery{Table: "orders"}

	f.publish(
		f.root,
		2,
		strings.Replace(ordersGraph, "{", `{"cache":{"ttl_seconds":60},`, 1),
	)
	f.exec(
		"insert into dataset_connections select $1,id,true from connections where name='pg'",
		f.root,
	)

	f.collector.release <- nil

	for range 2 {
		got, err := m.Query(f.viewer, f.root, q)
		require.NoError(t, err)
		require.Equal(t, [][]any{{int64(1)}}, got.Rows)
	}

	require.Equal(t, int32(1), f.collector.calls.Load())
	f.exec("update dataset_results set created_at=now()-interval '2 minutes'")

	f.collector.release <- nil

	got, err := m.Query(f.viewer, f.root, q)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(2)}}, got.Rows)

	rows, err := m.pool.Query(
		t.Context(),
		"select file_id from dataset_results order by id",
	)
	require.NoError(t, err)

	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	require.NoError(t, err)
	require.Len(t, ids, 2)

	for i, id := range ids {
		var n int

		require.NoError(
			t,
			m.pool.QueryRow(t.Context(), "select id from "+externalTable(id).Sanitize()).
				Scan(&n),
		)
		require.Equal(t, i+1, n)
	}

	f.exec("update dataset_connections set write_approved=false")

	_, err = m.Query(f.viewer, f.root, q)
	require.ErrorIs(t, err, models.ErrNotFound)
}
