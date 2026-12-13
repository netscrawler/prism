package auth

import (
	"regexp"
	"testing"
	"time"

	"support_bot/internal/audit"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestTelegramPrincipal(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		source    string
		disabled  bool
		denied    bool
		absent    bool
		checkedAt time.Time
		wantErr   error
	}{
		{name: "unlinked", absent: true, wantErr: ErrInvalidCredentials},
		{
			name:     "disabled",
			source:   "local",
			disabled: true,
			wantErr:  ErrInvalidCredentials,
		},
		{
			name:      "confirmed AD denial",
			source:    "ldap",
			denied:    true,
			checkedAt: now,
			wantErr:   ErrInvalidCredentials,
		},
		{
			name:      "stale AD rights",
			source:    "ldap",
			checkedAt: now.Add(-24*time.Hour - time.Second),
			wantErr:   ErrLDAPUnavailable,
		},
		{
			name:      "fresh LDAP editor",
			source:    "ldap",
			checkedAt: now.Add(-24 * time.Hour),
		},
		{name: "local editor", source: "local"},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			sessions, pool := newSessions(t)

			sessions.now = func() time.Time { return now }

			const tgID int64 = 123

			id := uuid.New()
			query := pool.ExpectQuery("GetAccountByTelegramID").WithArgs(tgID)

			if tt.absent {
				query.WillReturnError(pgx.ErrNoRows)
			} else {
				checkedAt := pgtype.Timestamptz{
					Time:  tt.checkedAt,
					Valid: !tt.checkedAt.IsZero(),
				}
				query.WillReturnRows(pgxmock.NewRows([]string{
					"id", "login", "source", "role", "permissions", "disabled",
					"ad_denied", "ad_checked_at", "must_change_password",
				}).AddRow(pgID(id), "tester", tt.source, RoleEditor,
					[]string{
						string(PermManageDelivery),
					}, tt.disabled, tt.denied, checkedAt, false),
				)
			}

			p, err := sessions.TelegramPrincipal(t.Context(), tgID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Zero(t, p)
			} else {
				require.NoError(t, err)
				require.Equal(t, id, p.AccountID)
				require.Equal(t, "tester", p.Login)
				require.Equal(t, audit.MethodBot, p.Method)
				require.True(t, p.TelegramLinked)
				require.True(t, HasPerm(p, PermManageDelivery))
			}

			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestAdminTelegramIDs(t *testing.T) {
	sessions, pool := newSessions(t)

	const filters = "where role = 'admin' and telegram_id is not null and not disabled and not ad_denied " +
		"and (source = 'local' or ad_checked_at >= $1::timestamptz)"

	pool.ExpectQuery(regexp.QuoteMeta(filters)).
		WithArgs(pgtype.Timestamptz{Time: testNow.Add(-24 * time.Hour), Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"telegram_id"}).AddRow(int64(11)).AddRow(int64(22)))

	ids, err := sessions.AdminTelegramIDs(t.Context())
	require.NoError(t, err)
	require.Equal(t, []int64{11, 22}, ids)
	require.NoError(t, pool.ExpectationsWereMet())
}
