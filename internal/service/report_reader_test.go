package service

import (
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestReportReaderGet(t *testing.T) {
	t.Parallel()

	accountID, reportID := uuid.New(), uuid.New()
	for _, tt := range []struct {
		name       string
		role       string
		visible    bool
		allAccess  bool
		archived   bool
		privileged bool
		missing    bool
		wantFound  bool
	}{
		{name: "viewer outside report groups", role: auth.RoleViewer},
		{name: "viewer and inactive shared report", role: auth.RoleViewer, allAccess: true},
		{name: "viewer in report group", role: auth.RoleViewer, visible: true, wantFound: true},
		{name: "editor reads archived private report", role: auth.RoleEditor, archived: true, privileged: true, wantFound: true},
		{name: "admin reads private report", role: auth.RoleAdmin, privileged: true, wantFound: true},
		{name: "unknown role cannot read", visible: true, allAccess: true},
		{name: "missing report", role: auth.RoleViewer, missing: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)
			t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

			id := pgtype.UUID{Bytes: reportID, Valid: true}
			query := pool.ExpectQuery("GetLKReport").WithArgs(
				pgtype.UUID{Bytes: accountID, Valid: true}, tt.privileged, id,
			)

			if tt.missing {
				query.WillReturnError(pgx.ErrNoRows)
			} else {
				query.WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"name",
					"dsl",
					"archived",
					"revision",
					"updated_at",
					"updated_by_id",
					"updated_by_login",
					"all_access",
					"viewer_visible",
					"groups",
					"desired_revision",
					"applied_revision",
					"scheduler_state",
					"version",
				}).AddRow(
					id, "quarterly", []byte(`{}`), tt.archived, int64(4), pgtype.Timestamptz{},
					pgtype.UUID{}, "ctl", tt.allAccess, tt.visible, []pgtype.UUID{}, int64(4), int64(3), "pending", int32(1),
				),
				)
			}

			row, err := NewReportReader(pool).Get(t.Context(), auth.Principal{
				AccountID: accountID, Role: tt.role,
			}, reportID)
			if !tt.wantFound {
				require.ErrorIs(t, err, models.ErrNotFound)
				require.Empty(t, row)

				return
			}

			require.NoError(t, err)
			require.Equal(t, id, row.ID)
			require.EqualValues(t, 4, row.Revision)
		})
	}
}
