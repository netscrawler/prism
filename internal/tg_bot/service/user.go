package service

import (
	"context"
	"errors"
	"log/slog"

	"support_bot/internal/models"
)

// UserProvider создаёт, читает, обновляет и удаляет пользователей Telegram.
type UserProvider interface {
	// Create сохраняет нового пользователя.
	Create(ctx context.Context, user *models.User) error

	// GetByUsername находит пользователя по имени Telegram.
	GetByUsername(ctx context.Context, username string) (*models.User, error)
	// GetAll возвращает всех зарегистрированных пользователей.
	GetAll(ctx context.Context) ([]models.User, error)
	// GetByTgID находит пользователя по идентификатору Telegram.
	GetByTgID(ctx context.Context, id int64) (*models.User, error)

	// Update сохраняет изменения пользователя.
	Update(ctx context.Context, user *models.User) error
	// Delete удаляет пользователя по идентификатору Telegram.
	Delete(ctx context.Context, tgID int64) error
}

// User управляет регистрацией пользователей и проверкой доступа к боту.
type User struct {
	// repo читает и изменяет записи в хранилище.
	repo UserProvider
	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewUser создаёт сервис пользователей с хранилищем и журналом.
func NewUser(repo UserProvider, log *slog.Logger) *User {
	l := log.With(slog.Any("module", "tg_bot.service.user"))

	return &User{
		repo: repo,
		log:  l,
	}
}

// GetAll возвращает всех зарегистрированных пользователей.
func (u *User) GetAll(ctx context.Context) ([]models.User, error) {
	users, err := u.repo.GetAll(ctx)
	if err != nil {
		u.log.ErrorContext(ctx, "loading all users", slog.Any("error", err))

		return nil, err
	}

	return users, nil
}

// IsAllowed проверяет, разрешён ли пользователю доступ к боту.
func (u *User) IsAllowed(ctx context.Context, id int64) (string, error) {
	user, err := u.repo.GetByTgID(ctx, id)
	if err != nil {
		u.log.ErrorContext(ctx, "allowed check failed", slog.Any("error", err))

		return models.Denied, err
	}

	return user.Role, nil
}

// CreateEmpty создаёт пользователя по имени до заполнения профиля Telegram.
func (u *User) CreateEmpty(
	ctx context.Context,
	username string,
	isAdmin bool,
) error {
	user := models.NewEmptyUser(username, isAdmin)

	err := u.repo.Create(ctx, &user)
	if err != nil {
		u.log.ErrorContext(ctx, "create empty user", slog.Any("error", err))

		return err
	}

	return nil
}

// update обновляет профиль пользователя после его обращения к боту.
func (u *User) update(ctx context.Context, usr *models.User) error {
	err := u.repo.Update(ctx, usr)
	if err != nil {
		u.log.ErrorContext(ctx, "updating user", slog.Any("error", err))

		return err
	}

	return nil
}

// AddUserComplete завершает регистрацию пользователя после получения его профиля.
func (u *User) AddUserComplete(ctx context.Context, user *models.User) error {
	return u.update(ctx, user)
}

// Delete удаляет пользователя по имени; основной администратор защищён от удаления,
// а другого администратора может удалить только основной.
func (u *User) Delete(
	ctx context.Context,
	username string,
	primeReq bool,
) error {
	user, err := u.repo.GetByUsername(ctx, username)
	if errors.Is(err, models.ErrNotFound) {
		return err
	}

	if err != nil {
		return models.ErrInternal
	}

	if user.IsPrimaryAdmin() {
		return errors.New("not allowed")
	}

	if user.IsAdmin() && !primeReq {
		return errors.New("deleting admin is a sin")
	}

	err = u.repo.Delete(ctx, user.TelegramID)
	if err != nil {
		return err
	}

	return nil
}

// GetByUsername возвращает пользователя по имени.
func (u *User) GetByUsername(
	ctx context.Context,
	uname string,
) (*models.User, error) {
	return u.repo.GetByUsername(ctx, uname)
}
