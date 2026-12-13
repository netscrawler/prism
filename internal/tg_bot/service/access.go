package service

import (
	"context"
	"errors"
	"log/slog"

	"support_bot/internal/auth"
)

func authorizeDelivery(
	ctx context.Context,
	lookup auth.TelegramPrincipalLookup,
	telegramID int64,
) error {
	actor, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return auth.ErrInvalidCredentials
	}

	current, err := lookup(ctx, telegramID)
	if err != nil && !errors.Is(err, auth.ErrInvalidCredentials) &&
		!errors.Is(err, auth.ErrLDAPUnavailable) {
		slog.ErrorContext(
			ctx,
			"recheck telegram delivery permission",
			slog.Any("error", err),
		)
	}

	if err != nil || actor.AccountID != current.AccountID ||
		current.MustChangePassword ||
		!auth.HasPerm(current, auth.PermManageDelivery) {
		return auth.ErrInvalidCredentials
	}

	return nil
}
