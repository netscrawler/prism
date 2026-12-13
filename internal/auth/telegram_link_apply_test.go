package auth

import (
	"errors"
	"testing"

	"support_bot/internal/audit"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestApplyTelegramLinkCode(t *testing.T) {
	const code = "AAAAAAAAAAAAAAAAAAAAAA"

	t.Run(
		"rejects malformed or noncanonical code before a query",
		func(t *testing.T) {
			sessions, _ := newSessions(t)
			for _, bad := range []string{"unknown", "AAAAAAAAAAAAAAAAAAAAAB", code + "=="} {
				require.ErrorIs(
					t,
					sessions.ApplyTelegramLinkCode(t.Context(), bad, 50),
					ErrInvalidTelegramLinkCode,
				)
			}
		},
	)

	cases := []struct {
		name        string
		lockErr     error
		consumeErr  error
		updateErr   error
		disabled    bool
		expectedErr error
	}{
		{
			name:        "unknown or expired",
			lockErr:     pgx.ErrNoRows,
			expectedErr: ErrInvalidTelegramLinkCode,
		},
		{
			name:        "concurrent replay",
			consumeErr:  pgx.ErrNoRows,
			expectedErr: ErrInvalidTelegramLinkCode,
		},
		{
			name:        "disabled account",
			disabled:    true,
			expectedErr: ErrInvalidTelegramLinkCode,
		},
		{
			name: "occupied telegram id",
			updateErr: &pgconn.PgError{
				Code: "23505", ConstraintName: "accounts_telegram_id_key",
			},
			expectedErr: ErrTelegramAlreadyLinked,
		},
		{name: "commits link and audit"},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			sessions, pool := newSessions(t)
			id := uuid.New()
			telegramID := int64(50)
			hash := HashToken(code)

			pool.ExpectBegin()

			lock := pool.ExpectQuery("LockAccountByTelegramLinkCode").
				WithArgs(hash)
			if tt.lockErr != nil {
				lock.WillReturnError(tt.lockErr)
			} else {
				lock.WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"telegram_id",
					"disabled",
					"must_change_password",
					"source",
					"role",
					"ad_denied",
					"ad_checked_at",
					"login",
				}).AddRow(pgID(id), (*int64)(nil), tt.disabled, false, "local", "viewer", false, pgtype.Timestamptz{}, "tester"))
			}

			if tt.lockErr == nil {
				consume := pool.ExpectQuery("ConsumeTelegramLinkCode").
					WithArgs(pgID(id), hash)
				if tt.consumeErr != nil {
					consume.WillReturnError(tt.consumeErr)
				} else {
					consume.WillReturnRows(
						pgxmock.NewRows([]string{"account_id"}).
							AddRow(pgID(id)),
					)
				}
			}

			if tt.lockErr == nil && tt.consumeErr == nil && !tt.disabled {
				update := pool.ExpectExec("SetAccountTelegramID").
					WithArgs(pgID(id), &telegramID)
				if tt.updateErr != nil {
					update.WillReturnError(tt.updateErr)
				} else {
					update.WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				}
			}

			if tt.expectedErr != nil {
				pool.ExpectRollback()

				if tt.updateErr != nil {
					expectTelegramApplyRejection(pool, id, audit.ResultConflict)
				} else if tt.disabled {
					expectTelegramApplyRejection(pool, id, audit.ResultDenied)
				}
			} else {
				pool.ExpectExec("InsertAuditEvent").WithArgs(
					pgID(id),
					"tester",
					pgxmock.AnyArg(),
					string(audit.MethodBot),
					"telegram_link.apply",
					"account",
					id.String(),
					string(audit.ResultSuccess),
					[]byte("{}"),
					"",
				).
					WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectCommit()
			}

			err := sessions.ApplyTelegramLinkCode(t.Context(), code, telegramID)
			if !errors.Is(err, tt.expectedErr) {
				t.Fatalf(
					"ApplyTelegramLinkCode error = %v, want %v",
					err,
					tt.expectedErr,
				)
			}

			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func expectTelegramApplyRejection(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	result audit.Result,
) {
	pool.ExpectExec("InsertAuditEvent").WithArgs(
		pgID(
			id,
		), "tester", pgxmock.AnyArg(), string(audit.MethodBot), auditTelegramLinkApply,
		"account", "", string(result), []byte("{}"), "",
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
}
