package store

import (
	"bytes"
	"testing"

	"prism/internal/auth"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	testReportDSL = `{
  "schema_version": 2,
  "name": "orders",
  "title": "Orders",
  "evaluation": "true",
  "uses_period": false,
  "x-ui": { "z": [1, 2],   "a": { "x": true } },
  "nodes": [
    {"id": "orders", "component": "src.http",
     "properties": {"card_uuid": "https://example.test/data"}},
    {"id": "report", "component": "snk.report", "inputs": ["orders"],
     "properties": {"title": "Orders", "formats": ["csv"],
       "layout": {"page": {"orientation": "portrait"},
         "rows": [{"blocks": [{"id": "orders", "type": "table", "w": 12, "table": "orders"}]}]}}}
  ]
}`
)

func mockReportStore(t *testing.T) (*ReportStore, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

	return NewReportStore(pool), pool
}

func TestReportStoreReadsDSLAndLinkedEntities(t *testing.T) {
	t.Parallel()

	reports, pool := mockReportStore(t)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	pool.ExpectQuery("GetBotReport").WithArgs(id, id).WillReturnRows(
		pgxmock.NewRows([]string{
			"id",
			"name",
			"dsl",
			"active",
			"archived",
			"revision",
			"updated_at",
			"updated_by_id",
			"updated_by_login",
			"creator_id",
			"owner_id",
			"owner_mask",
			"group_mask",
			"everyone_mask", "full_access",
		}).AddRow(id, "orders", []byte(testReportDSL), false, false, int64(1), pgtype.Timestamptz{}, pgtype.UUID{}, "ctl", pgtype.UUID{}, pgtype.UUID{}, int32(7), int32(0), int32(0), true),
	)
	pool.ExpectQuery("ListRecipientsByReportID").
		WithArgs(id, id).
		WillReturnRows(
			pgxmock.NewRows([]string{
				"name",
				"config",
				"remote_path",
				"thread_id",
				"email_id",
				"type",
				"need_delete_after_end_of_day",
				"dest",
				"copy",
				"subject",
				"body",
				"chat_id",
				"chat_title",
				"chat_type",
				"chat_description",
				"chat_is_active",
				"chat_ch_type",
			}),
		)
	pool.ExpectQuery("ListReportLinkedCrons").
		WithArgs(id, "orders").
		WillReturnRows(
			pgxmock.NewRows([]string{"cron", "name", "visible"}).
				AddRow(new("0 9 * * *"), new("morning"), true),
		)

	report, err := reports.GetByID(
		auth.WithPrincipal(t.Context(), auth.Principal{AccountID: id.Bytes}),
		id,
	)
	require.NoError(t, err)
	require.Equal(t, "Orders", report.Title)
	require.True(t, bytes.Equal([]byte(testReportDSL), report.DSL))
	require.False(t, report.UsesPeriod())
	require.Equal(t, models.PeriodToday, report.DefaultPeriod)

	crons, err := reports.GetLinkedCrons(
		auth.WithPrincipal(t.Context(), auth.Principal{AccountID: id.Bytes}),
		report.Name,
	)
	require.NoError(t, err)
	require.Equal(t, []models.SheduleUnit{
		{Name: "morning", Crontab: "0 9 * * *"},
	}, crons)
}

func TestReportStoreLoadPagedClampsPageAndHidesReportsFromViewer(t *testing.T) {
	t.Parallel()

	reports, pool := mockReportStore(t)
	account := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	report := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	pool.ExpectQuery("CountBotReports").WithArgs(true, account).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(11)))
	pool.ExpectQuery("ListBotReports").
		WithArgs(true, account, int64(10), int32(5)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "revision", "title", "uses_period"}).
			AddRow(report, "orders", int64(3), "Orders", true))

	page, total, err := reports.LoadPaged(t.Context(), 100, account.Bytes, true)
	require.NoError(t, err)
	require.Equal(t, 11, total)
	require.Equal(t, []models.BotReport{
		{
			ID:         report.Bytes,
			Name:       "orders",
			Title:      "Orders",
			Revision:   3,
			UsesPeriod: true,
		},
	}, page)

	pool.ExpectQuery("CountBotReports").WithArgs(false, account).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))

	page, total, err = reports.LoadPaged(t.Context(), 0, account.Bytes, false)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, page)
}
