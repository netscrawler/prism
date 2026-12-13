package store

import (
	"context"
	"fmt"
	"log/slog"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5/pgxpool"
)

// UserStore хранит пользователей Telegram и их роли в PostgreSQL.
type UserStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// log записывает события и ошибки хранилища.
	log *slog.Logger
}

// NewUserStore создаёт хранилище пользователей поверх пула PostgreSQL.
func NewUserStore(pool *pgxpool.Pool, log *slog.Logger) *UserStore {
	return &UserStore{
		q:   sqlcgen.New(pool),
		log: log.With(slog.Any("module", "store.user")),
	}
}

// Create сохраняет пользователя Telegram и его роль.
func (s *UserStore) Create(ctx context.Context, user *models.User) error {
	_, err := s.q.CreateUser(ctx, sqlcgen.CreateUserParams{
		TelegramID: user.TelegramID,
		Username:   &user.Username,
		FirstName:  &user.FirstName,
		LastName:   user.LastName,
		Role:       sqlcgen.UserRole(user.Role),
	})
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}

	return nil
}

// Update меняет Telegram ID и имя пользователя, сохраняя прежнюю роль.
func (s *UserStore) Update(ctx context.Context, user *models.User) error {
	if err := s.q.UpdateUser(ctx, sqlcgen.UpdateUserParams{
		Username:   &user.Username,
		TelegramID: user.TelegramID,
		FirstName:  &user.FirstName,
		LastName:   user.LastName,
	}); err != nil {
		return fmt.Errorf("update user: %w", err)
	}

	return nil
}

// GetByUsername возвращает пользователя по имени или ошибку отсутствия записи.
func (s *UserStore) GetByUsername(
	ctx context.Context,
	username string,
) (*models.User, error) {
	row, err := s.q.GetUserByUsername(ctx, &username)
	if err != nil {
		return nil, translateNoRows(err)
	}

	user := mapUserRow(
		row.ID,
		row.TelegramID,
		row.Username,
		row.FirstName,
		row.LastName,
		row.Role,
	)

	return &user, nil
}

// GetAll возвращает всех пользователей Telegram.
func (s *UserStore) GetAll(ctx context.Context) ([]models.User, error) {
	rows, err := s.q.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}

	users := make([]models.User, 0, len(rows))
	for _, row := range rows {
		users = append(
			users,
			mapUserRow(
				row.ID,
				row.TelegramID,
				row.Username,
				row.FirstName,
				row.LastName,
				row.Role,
			),
		)
	}

	return users, nil
}

// GetByTgID возвращает пользователя по Telegram ID или ошибку отсутствия записи.
func (s *UserStore) GetByTgID(
	ctx context.Context,
	id int64,
) (*models.User, error) {
	row, err := s.q.GetUserByTelegramID(ctx, id)
	if err != nil {
		return nil, translateNoRows(err)
	}

	user := mapUserRow(
		row.ID,
		row.TelegramID,
		row.Username,
		row.FirstName,
		row.LastName,
		row.Role,
	)

	return &user, nil
}

// GetAllAdmins возвращает пользователей с ролью admin или primary.
func (s *UserStore) GetAllAdmins(ctx context.Context) ([]models.User, error) {
	rows, err := s.q.ListAdmins(ctx)
	if err != nil {
		return nil, fmt.Errorf("list admins: %w", err)
	}

	users := make([]models.User, 0, len(rows))
	for _, row := range rows {
		users = append(
			users,
			mapUserRow(
				row.ID,
				row.TelegramID,
				row.Username,
				row.FirstName,
				row.LastName,
				row.Role,
			),
		)
	}

	return users, nil
}

// Delete удаляет пользователя по Telegram ID.
func (s *UserStore) Delete(ctx context.Context, tgID int64) error {
	if err := s.q.DeleteUser(ctx, tgID); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}

	return nil
}

// mapUserRow преобразует строку БД в модель пользователя.
func mapUserRow(
	id int32,
	telegramID int64,
	username, firstName, lastName *string,
	role sqlcgen.UserRole,
) models.User {
	return models.User{
		ID:         int(id),
		TelegramID: telegramID,
		Username:   derefStr(username),
		FirstName:  derefStr(firstName),
		LastName:   lastName,
		Role:       string(role),
	}
}
