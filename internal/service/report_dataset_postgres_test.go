package service

import (
	"testing"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportDatasetExtraction(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := localAccountContext(t, pool, auth.RoleEditor)
	writer := NewReportWriter(pool, nil)
	manager := &DatasetManager{pool: pool, q: sqlcgen.New(pool)}
	_, err := pool.Exec(
		ctx,
		`insert into connections(id,name,kind,properties,updated_by_login,updated_by_id)
	values ($1,'orders','http','{"base_url":"https://example.test"}','test',$2)`,
		uuid.New(),
		accessActor(ctx),
	)
	require.NoError(t, err)

	original, err := writer.Create(
		ctx,
		ReportInput{
			DSL: writeValidationDSL(
				`{"id":"data","component":"src.http","connection":"orders","properties":{}}`,
				`"parameters":[{"name":"city","type":"string"}],"x-ui":{"zoom":2},`,
			),
		},
	)
	require.NoError(t, err)

	id := uuid.UUID(original.ID.Bytes)
	input := DatasetCopy{
		Name:  "data",
		Nodes: []string{"data"},
		Outputs: []dsl.DatasetOutput{
			{
				Node:    "data",
				Table:   "data",
				Columns: []table.Column{{Name: "id", Type: table.Integer}},
			},
		},
	}
	check := func(revision int64, versions, consumers int) {
		t.Helper()

		var (
			raw  []byte
			rev  int64
			v, c int
		)

		require.NoError(t, pool.QueryRow(ctx, `select dsl,revision,
		(select count(*) from report_versions where report_id=$1),
		(select count(*) from dataset_consumers where consumer_id=$1)
		from reports where id=$1`, id).Scan(&raw, &rev, &v, &c))
		require.Equal(t, revision, rev)
		require.Equal(t, versions, v)
		require.Equal(t, consumers, c)

		if versions == 1 {
			require.JSONEq(t, string(original.Dsl), string(raw))
		}
	}
	rev := original.Revision

	var conflict *models.VersionConflictError

	_, err = writer.CopyDataset(ctx, id, rev+1, input)
	require.ErrorAs(t, err, &conflict)

	ds, err := writer.CopyDataset(ctx, id, rev, input)
	require.NoError(t, err)
	check(rev, 1, 0)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from dataset_connections").
			Scan(&count),
	)
	require.Zero(t, count)

	extraction := DatasetExtraction{Nodes: input.Nodes, DatasetID: ds}

	_, err = writer.ExtractDataset(ctx, id, rev, extraction)
	require.Error(t, err)

	exec := func(sql string) {
		t.Helper()

		_, e := pool.Exec(ctx, sql)
		require.NoError(t, e)
	}
	exec(
		"insert into dataset_connections(dataset_id,connection_id,approved) select d.id,c.id,true from datasets d cross join connections c",
	)

	_, version, err := manager.Draft(ctx, ds)
	require.NoError(t, err)

	_, err = manager.Publish(ctx, ds, version, nil)
	require.NoError(t, err)

	exec("update dataset_connections set approved=false")

	_, err = writer.ExtractDataset(ctx, id, rev, extraction)
	require.Error(t, err)
	check(rev, 1, 0)
	exec("update dataset_connections set approved=true")

	_, err = writer.ExtractDataset(ctx, id, rev+1, extraction)
	require.ErrorAs(t, err, &conflict)

	exec(
		"alter table audit_events add constraint fail_update check (action <> 'report.update' or result <> 'success')",
	)

	_, err = writer.ExtractDataset(ctx, id, rev, extraction)
	require.ErrorContains(t, err, "fail_update")
	check(rev, 1, 0)
	exec("alter table audit_events drop constraint fail_update")

	row, err := writer.ExtractDataset(ctx, id, rev, extraction)
	require.NoError(t, err)
	check(rev+1, 2, 1)

	report, err := dsl.Parse(row.Dsl)
	require.NoError(t, err)
	require.JSONEq(t, `{"zoom":2}`, string(report.XUI))
	require.Equal(t, dsl.DatasetSource, report.Nodes[0].Component)
	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from audit_events where action='report.update' and result='success'").
			Scan(&count),
	)
	require.Equal(t, 1, count)

	exec("update datasets set archived=true")

	input.Nodes = []string{report.Nodes[0].ID}
	input.Outputs[0].Node = input.Nodes[0]
	_, err = writer.CopyDataset(ctx, id, row.Revision, input)
	require.Error(t, err)
	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from datasets").Scan(&count),
	)
	require.Equal(t, 1, count)
}

func TestDatasetReportPeriod(t *testing.T) {
	t.Parallel()

	for _, props := range []string{
		`{"sql":"select PERIOD_FROM from _params"}`,
		`{"sql":"SELECT * FROM _params"}`,
		`{"sql":"select _params.* from data, _params"}`,
		`{"script":"return params.period_to"}`,
		`{"params":{"start":"string(period_from)"}}`,
	} {
		nodes := []dsl.Node{{Properties: []byte(props)}}
		require.Error(t, checkDatasetPeriod(t.Context(), nil, nodes))
	}

	require.NoError(
		t,
		checkDatasetPeriod(
			t.Context(),
			nil,
			[]dsl.Node{
				{Properties: []byte(`{"sql":"select city from _params"}`)},
			},
		),
	)
}
