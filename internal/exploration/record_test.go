package exploration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/processor/duck"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestHistoryInterruptedExecution(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner := uuid.New()
	_, err := h.Pool.Exec(
		ctx,
		"insert into accounts(id,login,source,role) values($1,'owner','local','viewer')",
		owner,
	)
	require.NoError(t, err)

	m := newSessions(t)
	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	req := TableRequest{
		Kind:       connection.Postgres,
		Connection: "analytics",
		Schema:     "public",
		Table:      "orders",
	}
	require.NoError(t, m.Use(owner, id, func(*duck.Session, string) error {
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		_, err = m.Execute(
			canceled,
			owner,
			id,
			SQLRequest{TableRequest: req},
			h,
			nil,
		)
		require.ErrorIs(t, err, context.Canceled)

		timeout, stop := context.WithTimeout(ctx, 10*time.Millisecond)
		defer stop()

		_, err = m.Execute(
			timeout,
			owner,
			id,
			SQLRequest{TableRequest: req},
			h,
			nil,
		)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		return nil
	}))

	entries, err := h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "timeout", entries[0].Status)
	require.Equal(t, "canceled", entries[1].Status)

	for _, e := range entries {
		require.Equal(t, e.Status, e.ErrorCode)
		require.Equal(t, req, e.TableRequest)
		require.Equal(t, int64(2), e.RowLimit)
		require.False(t, e.Available)
		require.Zero(t, e.Rows)
		require.Zero(t, e.Bytes)
	}
}

func TestStatementTimeout(t *testing.T) {
	t.Parallel()

	err := &pgconn.PgError{
		Code:    "57014",
		Message: "выполнение оператора отменено из-за тайм-аута",
	}
	require.True(t, statementTimeout(err))

	err.Message = "canceling statement due to user request"
	require.False(t, statementTimeout(err))
}

func TestPostgresTableDependencies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner, dataset, child, run, file := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := h.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into accounts(id,login,source,role) values($1,'owner','local','editor')",
		owner,
	)
	exec(`insert into datasets(id,owner_id,name,description,draft) values
 ($1,$3,'root','','{}'),($2,$3,'nested','','{}')`, dataset, child, owner)
	exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition)
 select id,2,name,description,draft from datasets`,
	)
	exec(`insert into connections(id,name,kind,properties,updated_by_login)
 values($1,'storage','postgres','{"read_only":false}','owner')`, uuid.New())
	exec(
		`insert into dataset_connections(dataset_id,connection_id,approved,write_approved)
 select $1,id,false,true from connections where name='storage'`,
		child,
	)
	exec(
		`update dataset_versions set definition='{"storage_connection":"storage"}' where dataset_id=$1`,
		child,
	)
	exec(
		"insert into runs(id,kind,state,author_id,finished_at) values($1,'test','succeeded',$2,now())",
		run,
		owner,
	)
	exec(
		`insert into artifacts(id,run_id,export_node,format,name,content_type,size_bytes,expires_at)
 values($1,$2,'out','prism_table','sales','application/x-ndjson',100,now()+interval '1 hour')`,
		file,
		run,
	)

	m := newSessions(t)
	limits := m.limits

	m.limits = func(ctx context.Context, id uuid.UUID) (auth.EffectiveLimits, error) {
		l, err := limits(ctx, id)

		l.RetentionSeconds = 600

		return l, err
	}

	for _, kind := range []connection.Kind{"dataset", "run"} {
		id, err := m.Create(ctx, owner)
		require.NoError(t, err)

		req := SQLRequest{Kind: kind, Table: "sales"}

		var datasets []sqlcgen.ResolveDatasetVersionParams

		if kind == "dataset" {
			req.DatasetID, req.Version = &dataset, new(2)
			req.DatasetParams = map[string]json.RawMessage{
				"n":     []byte("9007199254740993"),
				"token": []byte(`"private"`),
			}
			datasets = []sqlcgen.ResolveDatasetVersionParams{
				{DatasetID: pgID(dataset), Version: 2},
				{DatasetID: pgID(child), Version: 2},
			}
		} else {
			req.RunID, req.ArtifactID = &run, &file
		}

		req.ReadTable = func(context.Context, int64) (TableData, error) {
			return TableData{Table: &table.Table{
				Columns: []table.Column{{Name: "n", Type: table.Integer}},
				Rows:    [][]any{{int64(42)}},
			}, Datasets: datasets, Warning: "stale"}, nil
		}

		data, err := m.Execute(ctx, owner, id, req, h, nil)
		require.NoError(t, err)

		require.Equal(t, "stale", data.Warning)

		local := SQLRequest{Kind: "duckdb", SQL: "select * from " + data.Name}

		_, err = m.Execute(ctx, owner, id, local, h, nil)
		require.NoError(t, err)

		entries, err := h.Search(ctx, owner, "")
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(entries), 2)
		require.Equal(t, req.TableRequest, entries[1].TableRequest)

		if kind == "dataset" {
			require.Equal(
				t,
				`{"n": 9007199254740993}`,
				string(entries[1].DatasetParams),
			)
			require.Empty(t, entries[1].Params)
		}

		for _, e := range entries[:2] {
			require.True(t, e.Available)

			_, err = h.Result(ctx, owner, e.ID)
			require.NoError(t, err)
		}

		if kind == "dataset" {
			exec("update dataset_connections set write_approved=false")

			_, err = m.Execute(ctx, owner, id, local, h, nil)
			require.ErrorIs(t, err, connection.ErrNotFound)

			_, err = h.Result(ctx, owner, entries[0].ID)
			require.ErrorIs(t, err, pgx.ErrNoRows)
			exec("update dataset_connections set write_approved=true")

			_, err = h.Result(ctx, owner, entries[0].ID)
			require.NoError(t, err)
			exec("update datasets set owner_id=null where id=$1", child)
		} else {
			exec("update artifacts set expires_at=now() where id=$1", file)
		}

		_, err = m.Execute(ctx, owner, id, local, h, nil)
		require.ErrorIs(t, err, connection.ErrNotFound)

		for _, e := range entries[:2] {
			_, err = h.Result(ctx, owner, e.ID)
			require.ErrorIs(t, err, pgx.ErrNoRows)
		}

		matches, err := h.Search(ctx, owner, "SaLes")
		require.NoError(t, err)
		require.NotEmpty(t, matches)

		for _, e := range matches {
			require.False(t, e.Available)
		}
	}
}

func TestResultCompleteness(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner := uuid.New()
	_, err := h.Pool.Exec(
		ctx,
		"insert into accounts(id,login,source,role) values($1,'owner','local','viewer')",
		owner,
	)
	require.NoError(t, err)

	m := newSessions(t)
	limits, err := m.limits(ctx, owner)
	require.NoError(t, err)

	limits.Rows, limits.RetentionSeconds = 3, 600
	m.limits = func(context.Context, uuid.UUID) (auth.EffectiveLimits, error) {
		return limits, nil
	}

	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	check := func(query, want string, count int) *Result {
		t.Helper()

		req := SQLRequest{Kind: "duckdb", SQL: query}
		result, execErr := m.Execute(ctx, owner, id, req, h, nil)
		require.NoError(t, execErr)
		require.Len(t, result.Rows, count)

		require.Equal(t, want, result.Completeness)
		require.Equal(t, limits.Rows, result.RowLimit)

		return result
	}
	check("select * from range(2)", "complete", 2)
	check("select * from range(3)", "complete", 3)
	check("select * from range(4) limit 3", "complete", 3)

	partial := check("select * from range(4)", "truncated", 3)

	limits.Rows = 6

	derived := check("select count(*) from "+partial.Name, "unknown", 1)
	require.Equal(t, int64(3), derived.Rows[0][0])

	entries, err := h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, entries, 5)

	snapshot, err := h.Result(ctx, owner, entries[1].ID)
	require.NoError(t, err)
	require.Equal(t, entries[1].Bytes, int64(len(snapshot)))
	require.JSONEq(
		t,
		`{"columns":[{"name":"range","type":"integer"}],"rows":[[0],[1],[2]],"completeness":"truncated","row_limit":3}`,
		string(snapshot),
	)
}
