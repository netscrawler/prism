package connection

import (
	"context"
	"encoding/base64"
	"testing"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDatasetConnectionDestination(t *testing.T) {
	t.Parallel()

	pg := func(dsn string) PostgresConfig { return PostgresConfig{DSN: secret.String(dsn)} }
	require.False(t, datasetDestinationChanged(
		pg(
			"host=a,b user=test password=first",
		),
		pg("host=a,b user=test password=second"),
	))
	require.True(t, datasetDestinationChanged(
		pg("host=a,b user=test"), pg("host=a,c user=test")))
	require.True(t, datasetDestinationChanged(
		pg("host=a user=test"), pg("host=a user=other")))
	require.True(t, datasetDestinationChanged(
		pg("host=a port=5432"), pg("host=a port=5433")))
	require.True(t, datasetDestinationChanged(pg("invalid"), pg("host=a")))
	require.False(t, datasetDestinationChanged(
		HTTPConfig{
			BaseURL:  "https://a",
			Password: "old",
		},
		HTTPConfig{BaseURL: "https://a", Password: "new"},
	))
	require.True(t, datasetDestinationChanged(
		HTTPConfig{BaseURL: "https://a"}, HTTPConfig{BaseURL: "https://b"}))
	require.True(t, datasetDestinationChanged(
		PrometheusConfig{
			Grafana:       "g",
			DatasourceUID: "a",
		},
		PrometheusConfig{Grafana: "g", DatasourceUID: "b"},
	))
}

func TestPostgresDatasetPermissionOnUpdate(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	q := sqlcgen.New(pool)
	owner := uuid.New()
	dataset := scopeID(uuid.New())
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{ID: owner, Login: "editor", Method: audit.MethodSession},
	)
	_, err := pool.Exec(
		ctx,
		"insert into accounts(id,login,role,source) values ($1,'editor','editor','local')",
		owner,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into datasets(id,name,description,draft,owner_id)
 values ($1,'orders','','{"nodes":[{"component":"src.postgres","connection":"pg"}]}',$2)`,
		dataset,
		owner,
	)
	require.NoError(t, err)

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	source, err := NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	s := NewService(source, pool, func(*sqlcgen.Queries) UsageFinder {
		return usageFinderFunc(
			func(context.Context, Kind, string) ([]Usage, error) { return nil, nil },
		)
	})
	fields := PostgresFields{
		Host:     "a",
		Port:     5432,
		User:     "test",
		Database: "orders",
	}
	input := WriteInput{Name: "pg", Kind: Postgres, Postgres: &PostgresInput{
		PostgresFields: fields, Password: new("first"),
	}}
	item, err := s.Create(ctx, input)
	require.NoError(t, err)

	dashboard := sqlcgen.ApproveDashboardSourceParams{
		DashboardID: scopeID(uuid.New()), ConnectionID: scopeID(item.ID),
	}

	_, err = pool.Exec(
		ctx,
		"insert into dashboards(id,name,description,draft) values ($1,'orders','','{}')",
		dashboard.DashboardID,
	)
	require.NoError(t, err)

	pair := sqlcgen.ApproveDatasetConnectionParams{
		DatasetID:    dataset,
		ConnectionID: scopeID(item.ID),
	}
	require.NoError(t, q.ApproveDatasetConnection(ctx, pair))
	require.NoError(t, q.ApproveDashboardSource(ctx, dashboard))
	require.NoError(
		t,
		q.ApproveDatasetWrite(ctx, sqlcgen.ApproveDatasetWriteParams(pair)),
	)

	update := func(want bool) {
		t.Helper()

		item, err = s.Update(ctx, item.ID, item.Revision, input)
		require.NoError(t, err)

		approved, readErr := q.DatasetConnectionApproved(
			ctx,
			sqlcgen.DatasetConnectionApprovedParams(pair),
		)
		require.NoError(t, readErr)
		require.Equal(t, want, approved)

		allowed, checkErr := q.DashboardSourceApproved(
			ctx,
			sqlcgen.DashboardSourceApprovedParams(dashboard),
		)
		require.NoError(t, checkErr)
		require.Equal(t, want, allowed)

		writable, writeErr := q.DatasetWriteApproved(
			ctx,
			sqlcgen.DatasetWriteApprovedParams(pair),
		)
		require.NoError(t, writeErr)
		require.Equal(t, want, writable)

		card, cardErr := q.GetDataset(
			ctx,
			sqlcgen.GetDatasetParams{ID: dataset, Actor: scopeID(owner)},
		)
		require.NoError(t, cardErr)
		require.Equal(t, !want, card.ConnectionWarning)
	}

	input.Postgres.Password = new("second")

	update(true)

	input.Postgres.Host = "b"

	update(false)

	input.Postgres.Host = "a"

	update(false)
	require.NoError(t, q.ApproveDatasetConnection(ctx, pair))
	require.NoError(t, q.ApproveDashboardSource(ctx, dashboard))
	require.NoError(
		t,
		q.ApproveDatasetWrite(ctx, sqlcgen.ApproveDatasetWriteParams(pair)),
	)

	input.Postgres.Password = new("third")

	update(true)

	input.Postgres.Database = "sales"

	update(false)
}
