package service

import (
	"errors"
	"fmt"
	"testing"

	"prism/internal/auth"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestReportReaderGet(t *testing.T) {
	t.Parallel()

	accountID, reportID := uuid.New(), uuid.New()
	dbErr := errors.New("connection lost")

	for _, tt := range []struct {
		name       string
		role       string
		visible    bool
		allAccess  bool
		archived   bool
		privileged bool
		loadErr    error
		wantErr    error
	}{
		{
			name: "viewer outside report groups", role: auth.RoleViewer,
			wantErr: models.ErrNotFound,
		},
		{
			name: "viewer and inactive shared report", role: auth.RoleViewer,
			allAccess: true, wantErr: models.ErrNotFound,
		},
		{name: "viewer in report group", role: auth.RoleViewer, visible: true},
		{
			name: "editor reads archived private report", role: auth.RoleEditor,
			archived: true, privileged: true,
		},
		{name: "admin reads private report", role: auth.RoleAdmin, privileged: true},
		{
			name: "unknown role cannot read", visible: true, allAccess: true,
			wantErr: models.ErrNotFound,
		},
		{
			name: "missing report", role: auth.RoleViewer,
			loadErr: pgx.ErrNoRows, wantErr: models.ErrNotFound,
		},
		{
			name: "missing report for admin", role: auth.RoleAdmin, privileged: true,
			loadErr: fmt.Errorf("query: %w", pgx.ErrNoRows), wantErr: models.ErrNotFound,
		},
		{name: "database error", role: auth.RoleViewer, loadErr: dbErr, wantErr: dbErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)
			t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

			id := pgtype.UUID{Bytes: reportID, Valid: true}
			query := pool.ExpectQuery("GetReport").WithArgs(
				pgtype.UUID{Bytes: accountID, Valid: true}, tt.privileged, id,
			)

			if tt.loadErr != nil {
				query.WillReturnError(tt.loadErr)
			} else {
				query.WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"name",
					"dsl",
					"active",
					"archived",
					"revision",
					"updated_at",
					"updated_by_id",
					"updated_by_login",
					"all_access",
					"mask",
					"is_manager",
					"group_names",
					"groups_partial",
					"viewer_visible",
					"groups",
					"desired_revision",
					"applied_revision",
					"scheduler_state",
					"version",
				}).AddRow(
					id, "quarterly", []byte(`{}`), tt.visible, tt.archived, int64(4), pgtype.Timestamptz{},
					pgtype.UUID{}, "ctl", tt.allAccess, int32(7), true, []string{}, false, tt.visible, []pgtype.UUID{}, int64(4), int64(3), "pending", int32(1),
				),
				)
			}

			row, err := NewReportReader(pool).Get(t.Context(), auth.Principal{
				AccountID: accountID, Role: tt.role,
			}, reportID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Empty(t, row)

				return
			}

			require.NoError(t, err)
			require.Equal(t, id, row.ID)
			require.Equal(t, "quarterly", row.Name)
			require.JSONEq(t, "{}", string(row.Dsl))
			require.EqualValues(t, 4, row.Revision)
		})
	}
}
