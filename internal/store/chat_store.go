package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ChatStore хранит Telegram-чаты и ищет их по идентификатору или названию.
type ChatStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// log записывает события и ошибки хранилища.
	log *slog.Logger
}

// NewChatStore создаёт хранилище чатов поверх пула PostgreSQL.
func NewChatStore(pool *pgxpool.Pool, log *slog.Logger) *ChatStore {
	return &ChatStore{
		q:   sqlcgen.New(pool),
		log: log.With(slog.Any("module", "store.chat")),
	}
}

// Create сохраняет Telegram-чат и его статус активности.
func (s *ChatStore) Create(ctx context.Context, chat *models.TgChatDTO) error {
	_, err := s.q.CreateChat(ctx, sqlcgen.CreateChatParams{
		ChatID:      chat.ChatID,
		Title:       &chat.Title,
		Type:        chat.Type,
		Description: chat.Description,
		IsActive:    chat.IsActive,
		ChType:      chat.ChType,
	})
	if err != nil {
		return fmt.Errorf("create chat: %w", err)
	}

	return nil
}

// Exists проверяет наличие чата по уникальному Telegram ID: названия
// разных чатов могут совпадать.
func (s *ChatStore) Exists(ctx context.Context, chatID int64) (bool, error) {
	_, err := s.q.FindChatIDByChatID(ctx, chatID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("find chat by id: %w", err)
	}

	return true, nil
}

// GetByTitle возвращает чат с указанным названием или ошибку отсутствия записи.
func (s *ChatStore) GetByTitle(
	ctx context.Context,
	title string,
) (*models.TgChatDTO, error) {
	row, err := s.q.GetChatByTitle(ctx, &title)
	if err != nil {
		return nil, translateNoRows(err)
	}

	chat := mapChatRow(
		row.ID,
		row.ChatID,
		row.Title,
		row.Type,
		row.Description,
		row.IsActive,
		row.ChType,
	)

	return &chat, nil
}

// GetAll возвращает неактивные чаты из хранилища.
func (s *ChatStore) GetAll(ctx context.Context) ([]models.TgChatDTO, error) {
	rows, err := s.q.ListChats(ctx)
	if err != nil {
		return nil, fmt.Errorf("list chats: %w", err)
	}

	chats := make([]models.TgChatDTO, 0, len(rows))
	for _, row := range rows {
		chats = append(chats, mapChatRow(
			row.ID,
			row.ChatID,
			row.Title,
			row.Type,
			row.Description,
			row.IsActive,
			row.ChType,
		))
	}

	return chats, nil
}

// Delete удаляет чат по его Telegram-идентификатору.
func (s *ChatStore) Delete(ctx context.Context, chatID int64) error {
	if err := s.q.DeleteChat(ctx, chatID); err != nil {
		return fmt.Errorf("delete chat: %w", err)
	}

	return nil
}

// mapChatRow преобразует строку БД в модель чата.
func mapChatRow(
	id int32, chatID int64, title *string, chatType string,
	description *string, isActive bool, chType string,
) models.TgChatDTO {
	return models.TgChatDTO{
		ID:          int(id),
		ChatID:      chatID,
		Title:       derefStr(title),
		Type:        chatType,
		Description: description,
		IsActive:    isActive,
		ChType:      chType,
	}
}
