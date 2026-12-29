package exploration

import (
	"context"
	"testing"
	"time"

	"prism/internal/connection"
	"prism/internal/processor/duck"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestHistoryInterruptedExecution(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner := uuid.New()
	_, err := h.Pool.Exec(
		ctx,
		"insert into accounts(id,login,source,role) values($1,'owner','local','viewer')",
		owner,
	)
	require.NoError(t, err)

	m := newSessions(t)
	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	req := TableRequest{
		Kind:       connection.Postgres,
		Connection: "analytics",
		Schema:     "public",
		Table:      "orders",
	}
	require.NoError(t, m.Use(owner, id, func(*duck.Session, string) error {
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		_, err = m.Execute(
			canceled,
			owner,
			id,
			SQLRequest{TableRequest: req},
			h,
			nil,
		)
		require.ErrorIs(t, err, context.Canceled)

		timeout, stop := context.WithTimeout(ctx, 10*time.Millisecond)
		defer stop()

		_, err = m.Execute(
			timeout,
			owner,
			id,
			SQLRequest{TableRequest: req},
			h,
			nil,
		)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		return nil
	}))

	entries, err := h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "timeout", entries[0].Status)
	require.Equal(t, "canceled", entries[1].Status)

	for _, e := range entries {
		require.Equal(t, e.Status, e.ErrorCode)
		require.Equal(t, req, e.TableRequest)
		require.Equal(t, int64(2), e.RowLimit)
		require.False(t, e.Available)
		require.Zero(t, e.Rows)
		require.Zero(t, e.Bytes)
	}
}

func TestStatementTimeout(t *testing.T) {
	t.Parallel()

	err := &pgconn.PgError{
		Code:    "57014",
		Message: "выполнение оператора отменено из-за тайм-аута",
	}
	require.True(t, statementTimeout(err))

	err.Message = "canceling statement due to user request"
	require.False(t, statementTimeout(err))
}
