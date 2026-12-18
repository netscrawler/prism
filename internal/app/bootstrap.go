package app

import (
	"context"
	"fmt"
	"os"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	bootstrapPasswordEnv = "PRISM_BOOTSTRAP_ADMIN_PASSWORD"
)

// bootstrapAdmin убирает начальный пароль до запуска CEL и дочерних процессов.
func bootstrapAdmin(
	ctx context.Context,
	pool db.TxBeginner,
	webEnabled bool,
) error {
	password := os.Getenv(bootstrapPasswordEnv)
	// После обновления старый пароль тоже не должен быть доступен отчётам.
	for _, name := range []string{bootstrapPasswordEnv, "SBOT_BOOTSTRAP_ADMIN_PASSWORD"} {
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("unset %s: %w", name, err)
		}
	}

	if !webEnabled {
		return nil
	}

	return ensureFirstAdmin(ctx, pool, password)
}

// ensureFirstAdmin создаёт локального администратора только в пустой таблице.
func ensureFirstAdmin(
	ctx context.Context,
	pool db.TxBeginner,
	password string,
) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// В пустой таблице нет строки для FOR UPDATE. После ожидания блокировки
		// отдельный запрос увидит учётку, созданную другим экземпляром.
		if password != "" {
			const lock = "lock table accounts in share row exclusive mode"

			if _, err := tx.Exec(ctx, lock); err != nil {
				return fmt.Errorf("lock accounts for bootstrap: %w", err)
			}
		}

		var exists bool

		row := tx.QueryRow(ctx, "select exists (select from accounts)")
		if err := row.Scan(&exists); err != nil {
			return fmt.Errorf("check existing accounts: %w", err)
		}

		if exists {
			return nil
		}

		if password == "" {
			return fmt.Errorf(
				"%s is required for the first admin", bootstrapPasswordEnv,
			)
		}

		actx := audit.WithActor(ctx, audit.Actor{
			Login:  "system:bootstrap",
			Method: audit.MethodSystem,
			OpID:   uuid.NewString(),
		})
		// На tx метод Create использует точку сохранения в той же транзакции.
		if _, err := auth.NewAdmin(tx).Create(actx, auth.AdminCreate{
			Login: "admin", Role: auth.RoleAdmin, Password: password,
		}); err != nil {
			return fmt.Errorf(
				"create first admin with %s: %w", bootstrapPasswordEnv, err,
			)
		}

		return nil
	})
}
