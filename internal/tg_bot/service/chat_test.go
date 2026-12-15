package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/shareddelivery"
	service_mock "support_bot/internal/tg_bot/service/mock"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type fakeAdminNotifier struct{}

func (fakeAdminNotifier) AdminTelegramIDs(context.Context) ([]int64, error) {
	return nil, nil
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
		delivery.AddChat(ctx, telegramID, &models.TgChatDTO{ChatID: 22}),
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

func TestDeliveryAddChatResult(t *testing.T) {
	t.Parallel()

	dbErr := errors.New("connection reset")
	cases := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "success"},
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

			chat := models.NewTgChatDTO(200, "Same Title", "group", "")
			repo := service_mock.NewMockDeliveryProvider(t)
			repo.EXPECT().
				Create(ctx, shareddelivery.Chat, shareddelivery.WriteInput{
					Chat: shareddelivery.ChatInput{
						ChatID:      "200",
						Channel:     models.ChatTypeTg,
						Type:        "group",
						Title:       &chat.Title,
						Description: chat.Description,
						Active:      &chat.IsActive,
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
