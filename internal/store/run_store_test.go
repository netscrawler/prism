package store

import (
	"context"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

// newRunStoreForTest создаёт тестовое хранилище с подготовленными зависимостями.
func newRunStoreForTest(t *testing.T) (*RunStore, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}

	t.Cleanup(pool.Close)

	return &RunStore{q: sqlcgen.New(pool)}, pool
}

// TestRunStore_LastStatus проверяет статус последнего запуска и отсутствие запусков.
func TestRunStore_LastStatus(t *testing.T) {
	s, pool := newRunStoreForTest(t)

	pool.ExpectQuery("select prev.state").
		WithArgs(pgtype.UUID{Bytes: uuid.UUID{1}, Valid: true}).
		WillReturnError(pgx.ErrNoRows)

	st, ok, err := s.PreviousStatus(context.Background(), uuid.UUID{1})
	if err != nil || ok || st != "" {
		t.Fatalf(
			"no rows: got (%q, %v, %v), want (\"\", false, nil)",
			st,
			ok,
			err,
		)
	}

	pool.ExpectQuery("select prev.state").
		WithArgs(pgtype.UUID{Bytes: uuid.UUID{2}, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"status"}).AddRow("partial"))

	st, ok, err = s.PreviousStatus(context.Background(), uuid.UUID{2})
	if err != nil || !ok || st != models.RunStatusPartial {
		t.Fatalf(
			"row: got (%q, %v, %v), want (partial, true, nil)",
			st,
			ok,
			err,
		)
	}
}

// TestRunStore_LastSuccessHash проверяет хеш последнего успешного запуска и отсутствие хеша.
func TestRunStore_LastSuccessHash(t *testing.T) {
	s, pool := newRunStoreForTest(t)
	h := "abc"

	tests := []struct {
		// name задаёт имя тестового случая.
		name string
		// rows задаёт строки, возвращаемые заглушкой БД.
		rows *pgxmock.Rows
		// err задаёт ошибку, возвращаемую заглушкой.
		err error
		// want задаёт ожидаемое значение.
		want string
		// wantOK указывает, ожидается ли успешное получение значения.
		wantOK bool
	}{
		{
			"hash",
			pgxmock.NewRows([]string{"hash"}).AddRow(&h),
			nil,
			"abc",
			true,
		},
		{"no rows", nil, pgx.ErrNoRows, "", false},
		{
			"null",
			pgxmock.NewRows([]string{"hash"}).AddRow((*string)(nil)),
			nil,
			"",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := pool.ExpectQuery("select d.hash from reports").
				WithArgs("r")
			if tt.err != nil {
				q.WillReturnError(tt.err)
			} else {
				q.WillReturnRows(tt.rows)
			}

			got, ok, err := s.LastSuccessHash(context.Background(), "r")
			if err != nil || ok != tt.wantOK || got != tt.want {
				t.Fatalf(
					"got (%q, %v, %v), want (%q, %v, nil)",
					got,
					ok,
					err,
					tt.want,
					tt.wantOK,
				)
			}
		})
	}
}

// TestRunStore_List проверяет список запусков отчёта.
func TestRunStore_List(t *testing.T) {
	s, pool := newRunStoreForTest(t)
	started := time.Now().Truncate(time.Second)
	reason := "no data"
	ids := []pgtype.UUID{
		{Bytes: uuid.UUID{2}, Valid: true},
		{Bytes: uuid.UUID{1}, Valid: true},
	}
	moment := pgtype.Timestamptz{Time: started, Valid: true}

	pool.ExpectQuery("from runs").
		WithArgs("r", ids[0], pgxmock.AnyArg(), int32(5)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"report_name",
			"kind",
			"state",
			"skip_reason",
			"error_code",
			"error_message",
			"snapshot",
			"created_at",
			"started_at",
			"finished_at",
		}).
			AddRow(ids[0], new("r"), "telegram", "skipped", &reason, nil, nil, []byte(`{"telegram_chat_id":42}`), moment, moment, moment).
			AddRow(ids[1], new("r"), "web", "succeeded", nil, nil, nil, []byte(nil), moment, moment, moment),
		)

	code, message := "sql_failed", "Ошибка узла."
	pool.ExpectQuery("from run_node_telemetry").WithArgs(ids).
		WillReturnRows(pgxmock.NewRows([]string{
			"run_id",
			"node_id",
			"component",
			"state",
			"started_at",
			"duration_ms",
			"tables",
			"artifacts",
			"code",
			"message",
			"failed_format", "missing_column",
		}).
			AddRow(ids[1], "sink", "snk.report", "succeeded", moment, int64(11),
				[]byte(
					`[{"name":"in","rows":4}]`,
				), []byte(`[{"name":"out.csv","size":20}]`), &code, &message, nil, nil).
			AddRow(ids[1], "unused", "xf.sql", "pruned", pgtype.Timestamptz{}, int64(0),
				[]byte(
					"[]",
				), []byte("[]"), (*string)(nil), (*string)(nil), nil, nil),
		)

	runs, err := s.List(
		auth.WithPrincipal(
			t.Context(),
			auth.Principal{AccountID: ids[0].Bytes},
		),
		"r",
		5,
	)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}

	require.Len(t, runs, 2)

	got := runs[0]
	if got.Kind != models.RunKindTelegram ||
		got.Status != models.RunStatusSkipped ||
		got.Reason != "no data" ||
		got.Error != "" ||
		got.ChatID == nil ||
		*got.ChatID != 42 ||
		!got.StartedAt.Equal(started) {
		t.Fatalf("unexpected run: %+v", got)
	}

	require.Equal(t, uuid.UUID{2}, got.ID)
	require.Empty(t, got.Nodes)
	require.Equal(t, uuid.UUID{1}, runs[1].ID)
	require.Len(t, runs[1].Nodes, 2)

	node, unused := runs[1].Nodes[0], runs[1].Nodes[1]
	require.Equal(t, "sink", node.NodeID)
	require.Equal(t, "snk.report", node.Component)
	require.Equal(t, "succeeded", node.State)
	require.NotNil(t, node.StartedAt)
	require.True(t, node.StartedAt.Equal(started))
	require.EqualValues(t, 11, node.DurationMS)
	require.Equal(t, []models.RunNodeTable{{Name: "in", Rows: 4}}, node.Tables)
	require.Equal(
		t,
		[]models.RunNodeArtifact{{Name: "out.csv", Size: 20}},
		node.Artifacts,
	)
	require.Equal(t, code, node.Code)
	require.Equal(t, message, node.Message)
	require.Nil(t, unused.StartedAt)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestRunStore_PurgeJournal проверяет удаление старых запусков и число удалённых строк.
func TestRunStore_PurgeJournal(t *testing.T) {
	s, pool := newRunStoreForTest(t)

	pool.ExpectExec("delete from runs").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 7))

	n, err := s.PurgeJournal(t.Context())
	if err != nil || n != 7 {
		t.Fatalf("got (%d, %v), want (7, nil)", n, err)
	}

	require.NoError(t, pool.ExpectationsWereMet())
}
