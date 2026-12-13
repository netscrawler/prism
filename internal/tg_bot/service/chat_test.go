package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeChatProvider проверяет добавление чата: поиск дубликата должен идти по
// идентификатору чата, а вызов поиска по названию вызывает панику.
type fakeChatProvider struct {
	// existsFn задаёт ответ тестового хранилища о существовании чата.
	existsFn func(ctx context.Context, chatID int64) (bool, error)

	// createCalled считает вызовы создания чата.
	createCalled bool
	// createChat запоминает созданный чат.
	createChat *models.TgChatDTO
	// createErr задаёт ошибку создания чата.
	createErr error
}

// Create сохраняет новую запись в хранилище.
func (f *fakeChatProvider) Create(
	_ context.Context,
	chat *models.TgChatDTO,
) error {
	f.createCalled = true
	f.createChat = chat

	return f.createErr
}

// Exists возвращает подготовленный ответ о существовании чата.
func (f *fakeChatProvider) Exists(
	ctx context.Context,
	chatID int64,
) (bool, error) {
	return f.existsFn(ctx, chatID)
}

// GetByID вызывает панику при неожиданной загрузке чата.
func (f *fakeChatProvider) GetByID(
	context.Context,
	int32,
) (*models.TgChatDTO, error) {
	panic(
		"GetByID must not be called by Chat.Add: duplicates are checked by chat_id",
	)
}

// GetAll вызывает панику при неожиданном чтении списка чатов.
func (f *fakeChatProvider) GetAll(context.Context) ([]models.TgChatDTO, error) {
	panic("GetAll is not exercised by these tests")
}

// Delete вызывает панику при неожиданном удалении чата.
func (f *fakeChatProvider) Delete(context.Context, int32) error {
	panic("Delete is not exercised by these tests")
}

// fakeAdminNotifier возвращает пустой список администраторов для тестов уведомлений.
type fakeAdminNotifier struct{}

// AdminTelegramIDs возвращает пустой список адресатов.
func (fakeAdminNotifier) AdminTelegramIDs(context.Context) ([]int64, error) {
	return nil, nil
}

// newTestNotify создаёт отправитель уведомлений с пустым списком администраторов.
func newTestNotify() *Notify {
	return NewNotify(nil, fakeAdminNotifier{}, slog.Default())
}

const (
	testTGID int64 = 123
)

var deliveryActor = auth.Principal{
	AccountID:   uuid.New(),
	Role:        auth.RoleEditor,
	Permissions: []string{string(auth.PermManageDelivery)},
}

func allowedDeliveryLookup(context.Context, int64) (auth.Principal, error) {
	return deliveryActor, nil
}

func TestChatAddRejectsRevokedDeliveryPermission(t *testing.T) {
	repo := &fakeChatProvider{
		existsFn: func(context.Context, int64) (bool, error) {
			return false, nil
		},
	}
	lookup := func(_ context.Context, id int64) (auth.Principal, error) {
		require.Equal(t, testTGID, id)

		return auth.Principal{
			AccountID: deliveryActor.AccountID,
			Role:      auth.RoleEditor,
		}, nil
	}
	c := NewChat(repo, newTestNotify(), lookup)
	ctx := auth.WithPrincipal(t.Context(), deliveryActor)
	err := c.Add(ctx, testTGID, &models.TgChatDTO{ChatID: 22})
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	require.False(t, repo.createCalled)
}

// TestChat_Add_AllowsSameTitleWithDifferentChatID проверяет, что регистрация
// разрешена, если название совпадает с уже существующим чатом, но идентификатор
// Telegram отличается.
func TestChat_Add_AllowsSameTitleWithDifferentChatID(t *testing.T) {
	repo := &fakeChatProvider{
		existsFn: func(_ context.Context, chatID int64) (bool, error) {
			if chatID != 200 {
				t.Fatalf("Exists() called with chatID=%d, want 200", chatID)
			}

			return false, nil
		},
	}

	c := NewChat(repo, newTestNotify(), allowedDeliveryLookup)

	chat := &models.TgChatDTO{ChatID: 200, Title: "Same Title"}

	err := c.Add(auth.WithPrincipal(t.Context(), deliveryActor), testTGID, chat)
	if err != nil {
		t.Fatalf("Add() error = %v, want nil", err)
	}

	if !repo.createCalled {
		t.Error("Create() was not called, want it to be called")
	}

	if repo.createChat.ChatID != 200 {
		t.Errorf(
			"Create() called with ChatID=%d, want 200",
			repo.createChat.ChatID,
		)
	}
}

// TestChat_Add_RejectsDuplicateChatID проверяет, что регистрация отклоняется,
// когда идентификатор Telegram уже существует.
func TestChat_Add_RejectsDuplicateChatID(t *testing.T) {
	repo := &fakeChatProvider{
		existsFn: func(_ context.Context, chatID int64) (bool, error) {
			if chatID != 100 {
				t.Fatalf("Exists() called with chatID=%d, want 100", chatID)
			}

			return true, nil
		},
	}

	c := NewChat(repo, newTestNotify(), allowedDeliveryLookup)

	chat := &models.TgChatDTO{ChatID: 100, Title: "Existing Chat"}

	err := c.Add(auth.WithPrincipal(t.Context(), deliveryActor), testTGID, chat)
	if !errors.Is(err, models.ErrAlreadyExist) {
		t.Fatalf(
			"Add() error = %v, want errors.Is(err, models.ErrAlreadyExist)",
			err,
		)
	}

	if repo.createCalled {
		t.Error("Create() was called, want it not to be called")
	}
}

// TestChat_Add_LookupErrorNotifiesAndDoesNotCreate проверяет, что ошибка
// проверки существования чата приводит к отказу: создание не вызывается,
// ошибка одновременно относится к [models.ErrInternal] и к
// исходной ошибке БД, а уведомление администраторам отправляется без паники
// (список администраторов пуст).
func TestChat_Add_LookupErrorNotifiesAndDoesNotCreate(t *testing.T) {
	dbErr := errors.New("connection reset")

	repo := &fakeChatProvider{
		existsFn: func(context.Context, int64) (bool, error) {
			return false, dbErr
		},
	}

	c := NewChat(repo, newTestNotify(), allowedDeliveryLookup)

	chat := &models.TgChatDTO{ChatID: 300, Title: "Some Chat"}

	err := c.Add(auth.WithPrincipal(t.Context(), deliveryActor), testTGID, chat)
	if !errors.Is(err, models.ErrInternal) {
		t.Errorf(
			"Add() error = %v, want errors.Is(err, models.ErrInternal)",
			err,
		)
	}

	if !errors.Is(err, dbErr) {
		t.Errorf("Add() error = %v, want errors.Is(err, dbErr)", err)
	}

	if repo.createCalled {
		t.Error("Create() was called, want it not to be called")
	}
}
