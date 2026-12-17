package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"support_bot/internal/audit"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
)

// maintenanceCtl разбирает команду обслуживания восстановленной базы.
func maintenanceCtl(args []string) error {
	if len(args) == 0 || args[0] != "after-restore" {
		return errors.New("usage: ctl maintenance after-restore [-config path]")
	}

	fs := flag.NewFlagSet("ctl maintenance after-restore", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")

	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}

		return err
	}

	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	conn, err := setupDB(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeDB(ctx, conn)

	return afterRestore(ctx, conn.GetConn())
}

// afterRestore отзывает восстановленный доступ и завершает прежние запуски.
func afterRestore(ctx context.Context, pool db.TxBeginner) error {
	ctx = audit.WithActor(ctx, ctlActor())

	return db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		locked, lockErr := q.TryLockExecutorForMaintenance(ctx)
		if lockErr != nil {
			return fmt.Errorf("lock executor for maintenance: %w", lockErr)
		}

		if !locked {
			return errors.New("active run executor: stop all sbot instances")
		}

		if err := q.RevokeRestoredCredentials(ctx); err != nil {
			return fmt.Errorf("revoke restored credentials: %w", err)
		}

		if err := q.CancelRestoredQueuedRuns(ctx); err != nil {
			return fmt.Errorf("cancel restored queued runs: %w", err)
		}

		interrupted, err := q.InterruptStaleRunningRuns(ctx)
		if err != nil {
			return fmt.Errorf("interrupt restored running runs: %w", err)
		}

		for _, run := range interrupted {
			if markErr := q.MarkPendingDeliveriesUnknown(
				ctx,
				run.ID,
			); markErr != nil {
				return fmt.Errorf("recover pending deliveries: %w", markErr)
			}
		}

		if _, bumpErr := db.BumpSchedulerRevision(ctx, q); bumpErr != nil {
			return bumpErr
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "maintenance.after_restore", ObjectType: "database",
			ObjectKey: "restore", Result: audit.ResultSuccess,
		})
	})
}
