package store

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

// NewChatStoreForTest строит ChatStore поверх уже созданного *sqlcgen.Queries
// (например, на основе pgxmock-пула) для модульных тестов. Продакшен-код
// всегда использует NewChatStore.
func NewChatStoreForTest(q *sqlcgen.Queries) *ChatStore {
	return &ChatStore{q: q, log: slog.Default()}
}

// TestChatStore_GetByID_ReturnsPopulatedChat проверяет, что
// [ChatStore.GetByID] возвращает заполненную модель чата.
func TestChatStore_GetByID_ReturnsPopulatedChat(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	title := "Test Chat"
	description := "some description"

	pool.ExpectQuery("from chats where id = \\$1 and ch_type = 'tg'").
		WithArgs(int32(1)).
		WillReturnRows(pgxmock.NewRows(
			[]string{
				"id",
				"chat_id",
				"title",
				"type",
				"description",
				"is_active",
				"ch_type",
			},
		).
			AddRow(int32(1), int64(555), &title, "group", &description, true, "tg"),
		)

	s := NewChatStoreForTest(sqlcgen.New(pool))

	chat, err := s.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}

	if chat == nil {
		t.Fatal(
			"GetByID() returned nil chat, want a populated *models.TgChatDTO",
		)
	}

	if chat.ChatID != 555 || chat.Title != title || chat.Type != "group" {
		t.Errorf(
			"GetByID() = %+v, want ChatID=555 Title=%q Type=group",
			chat,
			title,
		)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestChatStore_Exists_ReturnsTrueForKnownChatID проверяет, что Exists
// возвращает true, когда запрос находит строку по chat_id.
func TestChatStore_Exists_ReturnsTrueForKnownChatID(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	pool.ExpectQuery("select id from chats where chat_id = \\$1 and ch_type = 'tg'").
		WithArgs(int64(555)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(int32(1)))

	s := NewChatStoreForTest(sqlcgen.New(pool))

	exists, err := s.Exists(context.Background(), 555)
	if err != nil {
		t.Fatalf("Exists() error = %v", err)
	}

	if !exists {
		t.Error("Exists() = false, want true")
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestChatStore_Exists_NoRowsIsFalse проверяет, что отсутствие строки
// (pgx.ErrNoRows) транслируется в exists=false без ошибки, а не в
// models.ErrNotFound — вызывающему коду достаточно булева результата.
func TestChatStore_Exists_NoRowsIsFalse(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	pool.ExpectQuery("select id from chats where chat_id = \\$1 and ch_type = 'tg'").
		WithArgs(int64(999)).
		WillReturnError(pgx.ErrNoRows)

	s := NewChatStoreForTest(sqlcgen.New(pool))

	exists, err := s.Exists(context.Background(), 999)
	if err != nil {
		t.Fatalf("Exists() error = %v, want nil", err)
	}

	if exists {
		t.Error("Exists() = true, want false")
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestChatStore_Exists_PropagatesQueryError проверяет, что ошибка БД,
// отличная от pgx.ErrNoRows, возвращается вызывающему коду обёрнутой,
// но с сохранением исходного значения для errors.Is.
func TestChatStore_Exists_PropagatesQueryError(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	dbErr := errors.New("connection reset")

	pool.ExpectQuery("select id from chats where chat_id = \\$1 and ch_type = 'tg'").
		WithArgs(int64(100)).
		WillReturnError(dbErr)

	s := NewChatStoreForTest(sqlcgen.New(pool))

	exists, err := s.Exists(context.Background(), 100)
	if exists {
		t.Error("Exists() = true, want false")
	}

	if !errors.Is(err, dbErr) {
		t.Fatalf("Exists() error = %v, want wrapped %v", err, dbErr)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestChatStore_GetAll_FiltersInactiveChats проверяет, что [ChatStore.GetAll]
// возвращает только неактивные чаты.
func TestChatStore_GetAll_FiltersInactiveChats(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	defer pool.Close()

	title := "Inactive Chat"

	pool.ExpectQuery("from chats where is_active = false and ch_type = 'tg'").
		WillReturnRows(pgxmock.NewRows(
			[]string{
				"id",
				"chat_id",
				"title",
				"type",
				"description",
				"is_active",
				"ch_type",
			},
		).
			AddRow(int32(2), int64(777), &title, "private", (*string)(nil), false, "tg"),
		)

	s := NewChatStoreForTest(sqlcgen.New(pool))

	chats, err := s.GetAll(context.Background())
	if err != nil {
		t.Fatalf("GetAll() error = %v", err)
	}

	if len(chats) != 1 || chats[0].IsActive {
		t.Errorf(
			"GetAll() = %+v, want exactly 1 chat with IsActive=false",
			chats,
		)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestChatStoreDeleteUsesRecordID(t *testing.T) {
	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	const (
		id    int32 = 19
		query       = "delete from chats where id = \\$1 and ch_type = 'tg'"
	)

	pool.ExpectBegin()
	pool.ExpectQuery("LockTelegramChatForDelete").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
	pool.ExpectQuery("ListRunsUsingDeliveryResource").WithArgs("chat", id).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	pool.ExpectExec(query).WithArgs(id).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectCommit()

	pool.ExpectBegin()
	pool.ExpectQuery("LockTelegramChatForDelete").WithArgs(id).
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectRollback()

	store := NewChatStoreForTest(sqlcgen.New(pool))

	store.pool = pool
	require.NoError(t, store.Delete(t.Context(), id))
	require.ErrorIs(t, store.Delete(t.Context(), id), models.ErrNotFound)
	require.NoError(t, pool.ExpectationsWereMet())
}
