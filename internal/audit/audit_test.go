package audit

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Запрос ниже задаёт команду вставки тестового события аудита.
const (
	// insertSQL содержит SQL вставки тестового события аудита.
	insertSQL = "insert into audit_events"
)

// newPool создаёт заглушку пула PostgreSQL для тестов аудита.
func newPool(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return pool
}

// TestWrite_Session проверяет запись действия пользователя с сессионной аутентификацией.
func TestWrite_Session(t *testing.T) {
	pool := newPool(t)
	id := uuid.New()
	ip := netip.MustParseAddr("10.0.0.1")
	ctx := WithActor(
		context.Background(),
		Actor{ID: id, Login: "bob", IP: ip, Method: MethodSession},
	)

	pool.ExpectBegin()
	pool.ExpectExec(insertSQL).WithArgs(
		pgtype.UUID{Bytes: id, Valid: true}, "bob", &ip, "session",
		"report.update", "report", "r1", "success",
		[]byte(`{"a":1}`), "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	err := store.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		return Write(ctx, q, Event{
			Action: "report.update", ObjectType: "report", ObjectKey: "r1",
			Result: ResultSuccess, Details: map[string]any{"a": 1},
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestWrite_InsertErrorRollsBack проверяет откат транзакции при ошибке вставки события аудита.
func TestWrite_InsertErrorRollsBack(t *testing.T) {
	pool := newPool(t)
	ctx := WithActor(
		context.Background(),
		Actor{Login: "bob", Method: MethodBot},
	)
	boom := errors.New("boom")

	pool.ExpectBegin()
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(),
	).WillReturnError(boom)
	pool.ExpectRollback()

	err := store.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		return Write(ctx, q, Event{Action: "a", Result: ResultFailed})
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wrapping boom", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestWrite_NoActor проверяет отказ записи события без инициатора в контексте.
func TestWrite_NoActor(t *testing.T) {
	pool := newPool(t)

	pool.ExpectBegin()
	pool.ExpectRollback()

	err := store.ExecTx(
		context.Background(),
		pool,
		func(q *sqlcgen.Queries) error {
			return Write(context.Background(), q, Event{Action: "a"})
		},
	)
	if err == nil || !strings.Contains(err.Error(), "no actor") {
		t.Fatalf("err = %v, want no actor", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestWrite_Ctl проверяет запись события команды управления с идентификатором операции.
func TestWrite_Ctl(t *testing.T) {
	pool := newPool(t)
	ctx := WithActor(
		context.Background(),
		Actor{Login: "root", Method: MethodCtl, OpID: "op-1"},
	)

	pool.ExpectBegin()
	pool.ExpectExec(insertSQL).WithArgs(
		pgtype.UUID{}, "root", (*netip.Addr)(nil), "ctl",
		"x", "", "", "denied", []byte(`{}`), "op-1",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	err := store.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		return Write(ctx, q, Event{Action: "x", Result: ResultDenied})
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestWriteStandalone проверяет отдельную запись события после отката основного действия.
func TestWriteStandalone(t *testing.T) {
	cause := errors.New("denied by policy")
	ev := Event{Action: "report.update", Result: ResultDenied}
	actorCtx := WithActor(
		context.Background(),
		Actor{Login: "bob", Method: MethodSession},
	)
	anyArgs := make([]any, 10)

	for i := range anyArgs {
		anyArgs[i] = pgxmock.AnyArg()
	}

	tests := []struct {
		// name называет тестовый сценарий.
		name string
		// ctx содержит контекст тестового сценария.
		ctx context.Context
		// expect содержит ожидаемое событие аудита.
		expect func(pgxmock.PgxPoolIface)
		// wantLog указывает, ожидается ли запись в журнале.
		wantLog bool
	}{
		{"success", actorCtx, func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectExec(insertSQL).WithArgs(anyArgs...).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			p.ExpectCommit()
		}, false},
		{"insert error", actorCtx, func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectExec(insertSQL).
				WithArgs(anyArgs...).
				WillReturnError(errors.New("boom"))
			p.ExpectRollback()
		}, true},
		{"no actor", context.Background(), func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectRollback()
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := newPool(t)
			tt.expect(pool)

			var buf bytes.Buffer

			err := WriteStandalone(
				tt.ctx,
				pool,
				slog.New(slog.NewTextHandler(&buf, nil)),
				ev,
				cause,
			)
			if err != cause { //nolint:errorlint // must be the very same error
				t.Fatalf("err = %v, want cause", err)
			}

			if got := strings.Contains(
				buf.String(),
				"write audit event",
			); got != tt.wantLog {
				t.Fatalf("log = %q, wantLog %v", buf.String(), tt.wantLog)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// conn содержит тестовые данные соединения для проверки сравнения полей.
type conn struct {
	// Name содержит имя тестового соединения.
	Name string `json:"name"`
	// Password содержит пароль тестового соединения.
	Password string `json:"password"`
	// Host содержит адрес тестового соединения.
	Host string `json:"host"`
}

// TestDiff проверяет сравнение разрешённых полей двух JSON-совместимых значений.
func TestDiff(t *testing.T) {
	old, updated := conn{"a", "secret-old", "h"}, conn{"b", "secret-new", "h"}

	got, err := Diff(old, updated, "name", "host")
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{"name": map[string]any{"old": "a", "new": "b"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "secret") ||
		strings.Contains(string(b), "password") {
		t.Fatalf("leak in %s", b)
	}

	got, err = Diff(nil, updated, "name")
	if err != nil {
		t.Fatal(err)
	}

	ch := got["name"].(map[string]any)
	if _, has := ch["old"]; has || ch["new"] != "b" {
		t.Fatalf("create diff = %v", got)
	}
}
