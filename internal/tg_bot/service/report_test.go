package service

import (
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/store"
	service_mock "support_bot/internal/tg_bot/service/mock"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReportPeriodChoiceChecksSavedRevisionAndParameters(t *testing.T) {
	t.Parallel()

	id, account := uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: account, Role: auth.RoleViewer},
	)
	repo := service_mock.NewMockReportProvider(t)
	svc := &Report{repo: repo}

	repo.EXPECT().
		BotReportForPeriod(ctx, id, account, false, false).
		Return(sqlcgen.GetBotReportForPeriodRow{
			Revision: 7,
			Dsl: []byte(`{"schema_version":2,"uses_period":true,"parameters":[
			{"name":"region","type":"string","required":true}
		]}`),
		}, nil).
		Twice()
	require.ErrorIs(
		t,
		svc.CheckPeriodChoice(ctx, id, 7, false),
		ErrReportRequiresRequest,
	)
	require.ErrorAs(
		t,
		svc.CheckPeriodChoice(ctx, id, 6, false),
		new(*store.VersionConflictError),
	)
	require.ErrorIs(
		t,
		svc.CheckPeriodChoice(ctx, id, 7, true),
		auth.ErrPermissionDenied,
	)
}

func TestReportListByAccountRole(t *testing.T) {
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin} {
		t.Run(role, func(t *testing.T) {
			account := uuid.New()
			ctx := auth.WithPrincipal(
				t.Context(),
				auth.Principal{AccountID: account, Role: role},
			)
			repo := service_mock.NewMockReportProvider(t)
			repo.EXPECT().LoadPaged(ctx, 1, account, role != auth.RoleViewer).
				Return([]models.ReportForTgLK{{Name: "r"}}, 1, nil)

			svc := &Report{repo: repo}
			_, err := svc.LoadReportsWithPagination(ctx)
			require.NoError(t, err)
		})
	}
}
