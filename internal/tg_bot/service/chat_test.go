package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/shareddelivery"
	"support_bot/internal/testpostgres"
	service_mock "support_bot/internal/tg_bot/service/mock"

	"github.com/google/uuid"
	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/require"
)

type fakeAdminNotifier struct{}

func (fakeAdminNotifier) AdminTelegramIDs(context.Context) ([]int64, error) {
	return nil, nil
}

func TestPostgresDeliveryListsOnlyInactiveTelegramChats(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	inactive, active, maxID := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `
		insert into chats (public_id, chat_id, title, type, description, is_active, ch_type) values
		  ($1, 123, 'Orders', 'group', 'Daily', false, 'tg'),
		  ($2, 456, 'Active', 'group', '', true, 'tg'),
		  ($3, 123, 'Other', 'group', '', false, 'max')`, inactive, active, maxID)
	require.NoError(t, err)

	delivery := NewDelivery(shareddelivery.NewStore(pool), nil, nil)
	chats, err := delivery.ListChats(ctx)
	require.NoError(t, err)
	require.Len(t, chats, 1)
	require.Equal(t, inactive, chats[0].ID)
	require.Equal(t, "123", *chats[0].ChatID)
	require.Equal(t, models.ChatTypeTg, *chats[0].Channel)
	require.Equal(t, "group", *chats[0].Type)
	require.Equal(t, "Orders", *chats[0].Title)
	require.Equal(t, "Daily", *chats[0].Description)
	require.False(t, *chats[0].Active)

	chat, err := delivery.GetChat(ctx, active)
	require.NoError(t, err)
	require.True(t, *chat.Active)

	_, err = delivery.GetChat(ctx, maxID)
	require.ErrorIs(t, err, models.ErrNotFound)
}

func TestDeliveryRejectsRevokedPermission(t *testing.T) {
	t.Parallel()

	const telegramID = 123

	actor := auth.Principal{
		AccountID: uuid.New(), Role: auth.RoleEditor,
		Permissions: []string{string(auth.PermManageDelivery)},
	}
	ctx := auth.WithPrincipal(t.Context(), actor)
	lookup := func(_ context.Context, id int64) (auth.Principal, error) {
		require.EqualValues(t, telegramID, id)

		return auth.Principal{
			AccountID: actor.AccountID,
			Role:      auth.RoleEditor,
		}, nil
	}

	delivery := NewDelivery(nil, nil, lookup)
	require.ErrorIs(
		t,
		delivery.AddChat(ctx, telegramID, telego.Chat{ID: 22}),
		auth.ErrInvalidCredentials,
	)
	require.ErrorIs(
		t,
		delivery.ToggleCron(ctx, telegramID, uuid.New(), 1),
		auth.ErrInvalidCredentials,
	)
	require.ErrorIs(
		t,
		delivery.RemoveChat(ctx, telegramID, uuid.New(), 1),
		auth.ErrInvalidCredentials,
	)
}

func TestAddChatNotification(t *testing.T) {
	t.Parallel()

	chat := telego.Chat{ID: -1001234567890, Title: "Заказы"}
	require.Equal(
		t,
		"Добавлен новый чат в рассылку: Чат: \n\tID: -1001234567890\n\tTitle: Заказы",
		addChatNotification(chat, nil),
	)
	require.Equal(
		t,
		"Ошибка добавления нового чата:\nЧат: \n\tID: -1001234567890\n\tTitle: Заказы\nОшибка: AlreadyExist",
		addChatNotification(chat, models.ErrAlreadyExist),
	)
}

func TestDeliveryAddChatResult(t *testing.T) {
	t.Parallel()

	dbErr := errors.New("connection reset")
	cases := []struct {
		name     string
		username string
		storeErr error
		wantErr  error
	}{
		{name: "success", username: "orders"},
		{
			name:     "duplicate",
			storeErr: shareddelivery.ErrKeyConflict,
			wantErr:  models.ErrAlreadyExist,
		},
		{name: "database error", storeErr: dbErr, wantErr: models.ErrInternal},
		{
			name:     "revoked in transaction",
			storeErr: auth.ErrPermissionDenied,
			wantErr:  auth.ErrPermissionDenied,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actor := auth.Principal{
				AccountID: uuid.New(), Role: auth.RoleEditor,
				Permissions: []string{string(auth.PermManageDelivery)},
			}
			ctx := auth.WithPrincipal(t.Context(), actor)
			lookup := func(context.Context, int64) (auth.Principal, error) {
				return actor, nil
			}

			chat := telego.Chat{
				ID:       -1001234567890,
				Title:    "Same Title",
				Type:     telego.ChatTypeGroup,
				Username: tc.username,
			}
			repo := service_mock.NewMockDeliveryProvider(t)
			repo.EXPECT().
				Create(ctx, shareddelivery.Chat, shareddelivery.WriteInput{
					Chat: shareddelivery.ChatInput{
						ChatID:      "-1001234567890",
						Channel:     models.ChatTypeTg,
						Type:        "group",
						Title:       &chat.Title,
						Description: &chat.Username,
						Active:      new(false),
					},
				}).
				Return(shareddelivery.Entity{}, tc.storeErr).
				Once()

			delivery := NewDelivery(
				repo,
				NewNotify(nil, fakeAdminNotifier{}, slog.Default()),
				lookup,
			)
			err := delivery.AddChat(ctx, 123, chat)
			require.ErrorIs(t, err, tc.wantErr)

			if errors.Is(tc.storeErr, dbErr) {
				require.ErrorIs(t, err, dbErr)
			}
		})
	}
}
