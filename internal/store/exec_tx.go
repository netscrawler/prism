package store

import (
	"context"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
)

type txBeginner = db.TxBeginner

// ExecTx выполняет запросы в одной транзакции.
func ExecTx(
	ctx context.Context,
	pool txBeginner,
	fn func(*sqlcgen.Queries) error,
) error {
	return db.ExecTx(ctx, pool, fn)
}
