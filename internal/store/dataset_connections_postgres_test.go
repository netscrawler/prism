package store

import (
	"testing"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetConnections(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := postgresReportPool(t)
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	q := sqlcgen.New(tx)
	exec := func(query string, args ...any) {
		t.Helper()

		_, execErr := tx.Exec(ctx, query, args...)
		require.NoError(t, execErr)
	}

	owner, editor, id := uuid.New(), uuid.New(), uuid.New()
	prom, grafana, http, secret := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	exec(`insert into accounts(id,login,role,source) values
        ($1,'owner','editor','local'),($2,'editor','editor','local')`, owner, editor)
	exec(
		`insert into datasets(id,name,description,draft,owner_id) values($1,'test','','{}',$2)`,
		id,
		owner,
	)
	exec(
		`insert into secrets(id,name,value,host,updated_by_id) values($1,'key','','example.test',$2)`,
		secret,
		owner,
	)
	exec(
		`insert into connections(id,name,kind,properties,http_secret_name,updated_by_id,updated_by_login) values
        ($1,'metrics','prometheus','{"grafana":"proxy"}',null,$4,'owner'),
        ($2,'proxy','grafana','{}',null,$4,'owner'),
        ($3,'api','http','{"base_url":"https://example.test"}','key',$4,'owner')`,
		prom,
		grafana,
		http,
		owner,
	)
	exec(`update source_access set everyone_mask=2`)

	nodes := []dsl.Node{
		{Component: "src.prometheus", Connection: "metrics"},
		{Component: "src.http", Connection: "api", Properties: []byte("{}")},
	}
	ids, err := DatasetConnectionIDs(ctx, q, append(nodes, nodes[0]))
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{prom, grafana, http}, ids)

	graph := dsl.Dataset{Nodes: nodes}
	edit := func() error { return CheckDatasetEditor(ctx, q, id, editor, graph) }
	access := func() error { return CheckDatasetConnections(ctx, q, id, graph) }

	exec(
		`insert into dataset_grants(dataset_id,account_id,level) values($1,$2,'view')`,
		id,
		editor,
	)
	require.ErrorIs(t, edit(), auth.ErrPermissionDenied)
	exec(`update dataset_grants set level='edit'`)
	require.NoError(t, edit())
	exec(
		`insert into dataset_connections values ($1,$2,true),($1,$3,true)`,
		id,
		prom,
		http,
	)
	require.ErrorIs(t, access(), connection.ErrNotFound)
	exec(`insert into dataset_connections values ($1,$2,true)`, id, grafana)
	require.NoError(t, access())

	graph.StorageConnection = "api"

	require.ErrorIs(t, edit(), connection.ErrNotFound)
	require.ErrorIs(t, access(), connection.ErrNotFound)

	storage := uuid.New()
	exec(
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login)
        values($1,'warehouse','postgres','{"read_only":false}',$2,'owner')`,
		storage,
		owner,
	)

	graph.StorageConnection = "warehouse"

	require.ErrorIs(t, edit(), connection.ErrNotFound)
	exec("update source_access set everyone_mask=2 where id=$1", storage)
	require.NoError(t, edit())
	exec("insert into dataset_connections values ($1,$2,true)", id, storage)
	require.ErrorIs(t, access(), connection.ErrNotFound)
	exec(
		"update dataset_connections set write_approved=true where connection_id=$1",
		storage,
	)
	require.NoError(t, access())
	exec(
		`update connections set properties='{"read_only":true}' where id=$1`,
		storage,
	)
	require.ErrorIs(t, edit(), connection.ErrNotFound)
	require.ErrorIs(t, access(), connection.ErrNotFound)

	graph.StorageConnection = ""

	for _, source := range []uuid.UUID{grafana, secret, http} {
		exec(`update source_access set everyone_mask=0 where id=$1`, source)
		require.ErrorIs(t, edit(), connection.ErrNotFound)
		require.NoError(t, access())
		exec(`update source_access set everyone_mask=2 where id=$1`, source)
	}

	exec(
		`update dataset_connections set approved=false where connection_id=$1`,
		http,
	)
	require.ErrorIs(t, access(), connection.ErrNotFound)
	require.NoError(t, edit())

	local := uuid.New()

	nodes[1].Connection = "@report:" + local.String()
	exec(
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login)
        values($1,$2,'http','{}',$3,'editor')`,
		local,
		nodes[1].Connection,
		editor,
	)
	exec(`insert into dataset_connections values ($1,$2,true)`, id, local)

	require.ErrorIs(t, edit(), connection.ErrNotFound)
	require.ErrorIs(t, access(), connection.ErrNotFound)
}
