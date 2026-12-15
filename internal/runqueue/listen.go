package runqueue

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

func listenRuns(
	ctx context.Context,
	config *pgx.ConnConfig,
	wake chan<- struct{},
	log *slog.Logger,
) {
	for ctx.Err() == nil {
		err := subscribeRuns(ctx, config, wake)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			log.WarnContext(ctx, "run queue notifications unavailable")
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(pollInterval):
		}
	}
}

func subscribeRuns(
	ctx context.Context,
	config *pgx.ConnConfig,
	wake chan<- struct{},
) (resultErr error) {
	setup, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()

	// Выделенное соединение не занимает слот пула воркеров.
	conn, err := pgx.ConnectConfig(setup, config.Copy())
	if err != nil {
		return err
	}

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			dbTimeout,
		)
		defer closeCancel()

		if err := conn.Close(closeCtx); err != nil {
			resultErr = errors.Join(resultErr, err)
		}
	}()

	if _, err := conn.Exec(setup, "listen runs"); err != nil {
		return err
	}

	cancel()

	for {
		// Пустое уведомление будит все свободные слоты и объединяет повторные сигналы.
		for range cap(wake) {
			select {
			case wake <- struct{}{}:
			default:
			}
		}

		if _, err := conn.WaitForNotification(ctx); err != nil {
			return err
		}
	}
}
