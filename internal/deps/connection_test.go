package deps

import (
	"testing"

	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestConnectionUsageFinder(t *testing.T) {
	t.Parallel()

	const report = `{
	  "schema_version": 2,
	  "nodes": [
	    {"id":"jira","component":"src.jira","properties":{}},
	    {"id":"direct_grafana","component":"src.grafana_alerts","connection":"dash","properties":{}},
	    {"id":"metrics","component":"src.prometheus","connection":"metrics","properties":{}},
	    {"id":"http","component":"src.http","properties":{"card_uuid":"https://example.test"}}
	  ]
	}`

	for _, tc := range []struct {
		name       string
		kind       connection.Kind
		connection string
		nodes      []string
	}{
		{name: "default", kind: connection.Jira, connection: "default", nodes: []string{"jira"}},
		{name: "grafana", kind: connection.Grafana, connection: "dash", nodes: []string{"direct_grafana", "metrics"}},
		{name: "http url", kind: connection.HTTP, connection: "https://example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			q := sqlcgen.New(pool)
			pool.ExpectQuery("GetConnectionStats").
				WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(1), false))

			source, err := connection.NewProvider(
				t.Context(),
				q,
				nil,
			)
			require.NoError(t, err)

			connectionID := uuid.New()
			idArg := pgtype.UUID{Bytes: connectionID, Valid: true}
			pool.ExpectQuery("GetConnectionByID").WithArgs(idArg).
				WillReturnRows(pgxmock.NewRows([]string{
					"id", "name", "kind", "properties", "secrets", "revision",
					"updated_at", "updated_by_id", "updated_by_login",
				}).AddRow(idArg, tc.connection, string(tc.kind), []byte("{}"), []byte(nil), int64(4),
					pgtype.Timestamptz{}, pgtype.UUID{}, "ctl"))

			if tc.kind == connection.Grafana {
				pool.ExpectQuery("ListPrometheusUsingGrafana").
					WithArgs(tc.connection).
					WillReturnRows(pgxmock.NewRows([]string{"name"}).AddRow("metrics"))
			}

			id := uuid.New()
			pool.ExpectQuery("ListConnectionUsageReports").
				WillReturnRows(pgxmock.NewRows([]string{"id", "name", "dsl", "archived"}).
					AddRow(pgtype.UUID{Bytes: id, Valid: true}, "archived-report", []byte(report), true),
				)

			pool.ExpectQuery("ListRunsUsingConnection").
				WithArgs(idArg).
				WillReturnRows(pgxmock.NewRows([]string{"id"}))

			service := connection.NewService(
				source,
				pool,
				NewConnectionUsageFinder,
			)
			detail, err := service.Get(t.Context(), connectionID)
			require.NoError(t, err)
			require.Equal(t, connectionID, detail.ID)
			require.Equal(t, connection.DBMode, detail.Source)
			require.Equal(t, int64(4), detail.Revision)
			require.NoError(t, pool.ExpectationsWereMet())

			if len(tc.nodes) == 0 {
				require.Empty(t, detail.Usage)

				return
			}

			require.Equal(t, []connection.Usage{{
				ReportID: id, ReportName: "archived-report",
				Archived: true, NodeIDs: tc.nodes,
			}}, detail.Usage)
		})
	}
}
