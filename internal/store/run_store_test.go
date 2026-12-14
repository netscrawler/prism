package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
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

	return &RunStore{q: sqlcgen.New(pool), pool: pool}, pool
}

// TestRunStore_Insert_TruncatesErrorByRunes проверяет усечение длинной ошибки по символам Unicode.
func TestRunStore_Insert_TruncatesErrorByRunes(t *testing.T) {
	s, pool := newRunStoreForTest(t)

	long := strings.Repeat("ы", 5000)
	want := strings.Repeat("ы", 4000)
	now := time.Now()

	pool.ExpectExec("insert into report_runs").
		WithArgs("r", "cron", "failed", (*string)(nil), &want, (*int64)(nil), pgxmock.AnyArg(), pgxmock.AnyArg(), (*string)(nil), int64(0)).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err := s.Insert(context.Background(), models.Run{
		ReportName: "r",
		Kind:       models.RunKindCron,
		Status:     models.RunStatusFailed,
		Error:      long,
		StartedAt:  now,
		FinishedAt: now,
	})
	if err != nil {
		t.Fatalf("Insert() error = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestRunStore_Insert_EmptyStringsAreNil проверяет запись пустых строк как NULL.
func TestRunStore_Insert_EmptyStringsAreNil(t *testing.T) {
	s, pool := newRunStoreForTest(t)
	now := time.Now()

	pool.ExpectExec("insert into report_runs").
		WithArgs("r", "manual", "success", (*string)(nil), (*string)(nil), (*int64)(nil), pgxmock.AnyArg(), pgxmock.AnyArg(), (*string)(nil), int64(0)).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err := s.Insert(context.Background(), models.Run{
		ReportName: "r",
		Kind:       models.RunKindManual,
		Status:     models.RunStatusSuccess,
		StartedAt:  now,
		FinishedAt: now,
	})
	if err != nil {
		t.Fatalf("Insert() error = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestRunStore_InsertsNodeTelemetryAtomically(t *testing.T) {
	writeErr := errors.New("cannot insert telemetry")

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"commit", nil},
		{"rollback", writeErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, pool := newRunStoreForTest(t)
			now := time.Now()
			run := models.Run{
				ID:         42,
				ReportName: "r",
				Kind:       models.RunKindWeb,
				Status:     models.RunStatusSuccess,
				StartedAt:  now,
				FinishedAt: now,
				Nodes: []models.RunNodeTelemetry{
					{
						NodeID:    "sink",
						Component: "snk.report",
						State:     "succeeded",
						Artifacts: []models.RunNodeArtifact{
							{Name: "out.csv", Size: 100},
						},
					},
				},
			}

			const rows = `[{"node_id":"sink","component":"snk.report","state":"succeeded","duration_ms":0,"artifacts":[{"name":"out.csv","size":100}]}]`

			pool.ExpectQuery("nextval").
				WillReturnRows(pgxmock.NewRows([]string{"nextval"}).AddRow(run.ID))

			id, err := s.ReserveID(t.Context())
			require.NoError(t, err)
			require.Equal(t, run.ID, id)

			pool.ExpectBegin()
			pool.ExpectExec("insert into report_runs").
				WithArgs("r", "web", "success", (*string)(nil), (*string)(nil), (*int64)(nil), pgxmock.AnyArg(), pgxmock.AnyArg(), (*string)(nil), id).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))

			insert := pool.ExpectExec("insert into run_node_telemetry").
				WithArgs(id, []byte(rows))
			if tc.err != nil {
				insert.WillReturnError(tc.err)
				pool.ExpectRollback()
			} else {
				insert.WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectCommit()
			}

			pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)

			require.ErrorIs(t, s.Insert(t.Context(), run), tc.err)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

// TestRunStore_LastStatus проверяет статус последнего запуска и отсутствие запусков.
func TestRunStore_LastStatus(t *testing.T) {
	s, pool := newRunStoreForTest(t)

	pool.ExpectQuery("select status from report_runs").
		WithArgs("none").
		WillReturnError(pgx.ErrNoRows)

	st, ok, err := s.LastStatus(context.Background(), "none")
	if err != nil || ok || st != "" {
		t.Fatalf(
			"no rows: got (%q, %v, %v), want (\"\", false, nil)",
			st,
			ok,
			err,
		)
	}

	pool.ExpectQuery("select status from report_runs").WithArgs("r").
		WillReturnRows(pgxmock.NewRows([]string{"status"}).AddRow("partial"))

	st, ok, err = s.LastStatus(context.Background(), "r")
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
			pgxmock.NewRows([]string{"data_hash"}).AddRow(&h),
			nil,
			"abc",
			true,
		},
		{"no rows", nil, pgx.ErrNoRows, "", false},
		{
			"null",
			pgxmock.NewRows([]string{"data_hash"}).AddRow((*string)(nil)),
			nil,
			"",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := pool.ExpectQuery("select data_hash from report_runs").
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
	reason, chat := "no data", int64(42)

	pool.ExpectQuery("from report_runs").WithArgs("r", int32(5)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"report_name",
			"kind",
			"status",
			"reason",
			"error",
			"chat_id",
			"started_at",
			"finished_at",
		}).
			AddRow(int64(2), "r", "lk", "skipped", &reason, (*string)(nil), &chat, started, started).
			AddRow(int64(1), "r", "web", "success", (*string)(nil), (*string)(nil), (*int64)(nil), started, started),
		)

	code, message := "sql_failed", "Ошибка узла."
	pool.ExpectQuery("from run_node_telemetry").WithArgs([]int64{2, 1}).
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
		}).
			AddRow(int64(1), "sink", "snk.report", "succeeded", started, int64(11),
				[]byte(
					`[{"name":"in","rows":4}]`,
				), []byte(`[{"name":"out.csv","size":20}]`), &code, &message).
			AddRow(int64(1), "unused", "xf.sql", "pruned", nil, int64(0),
				[]byte("[]"), []byte("[]"), (*string)(nil), (*string)(nil)))

	runs, err := s.List(context.Background(), "r", 5)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}

	require.Len(t, runs, 2)

	got := runs[0]
	if got.Kind != models.RunKindLK || got.Status != models.RunStatusSkipped ||
		got.Reason != "no data" || got.Error != "" || got.ChatID == nil || *got.ChatID != 42 ||
		!got.StartedAt.Equal(started) {
		t.Fatalf("unexpected run: %+v", got)
	}

	require.EqualValues(t, 2, got.ID)
	require.Empty(t, got.Nodes)
	require.EqualValues(t, 1, runs[1].ID)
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

// TestRunStore_DeleteOlderThan проверяет удаление старых запусков и число удалённых строк.
func TestRunStore_DeleteOlderThan(t *testing.T) {
	s, pool := newRunStoreForTest(t)

	pool.ExpectExec("delete from report_runs").WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 7))

	n, err := s.DeleteOlderThan(context.Background(), time.Now())
	if err != nil || n != 7 {
		t.Fatalf("got (%d, %v), want (7, nil)", n, err)
	}
}
