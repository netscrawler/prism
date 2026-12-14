package service

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/auth"
	eventcreator "support_bot/internal/event_creator"
	"support_bot/internal/models"
	service_mock "support_bot/internal/tg_bot/service/mock"

	"github.com/stretchr/testify/require"
)

// TestGenerateReportPeriod проверяет передачу периода в событие разовой генерации отчёта.
func TestGenerateReportPeriod(t *testing.T) {
	outSp := make(chan models.SpecialEventForLK, 2)
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{Role: auth.RoleEditor},
	)
	repo := service_mock.NewMockReportProvider(t)
	repo.EXPECT().
		GetByName(ctx, "r").
		Return(&models.Report{DSL: []byte(`{"schema_version":2,"parameters":[
			{"name":"region","type":"string","required":true,"default":"msk"}
		]}`)}, nil).
		Twice()

	svc := &Report{
		repo:     repo,
		EventAPI: eventcreator.NewEventAPI(nil, outSp),
		log:      slog.Default(),
	}
	chat := &models.Chat{ChatID: 1}

	y := models.PeriodYesterday

	if err := svc.GenerateReportByName(ctx, "r", chat, y); err != nil {
		t.Fatal(err)
	}

	if err := svc.GenerateTestReportByName(ctx, "r", chat, y); err != nil {
		t.Fatal(err)
	}

	seen := map[bool]bool{}

	for range 2 {
		select {
		case ev := <-outSp:
			seen[ev.Test] = true

			if ev.Period != y {
				t.Errorf("period=%q, want yesterday", ev.Period)
			}

		case <-time.After(time.Second):
			t.Fatal("no event")
		}
	}

	if !seen[true] || !seen[false] {
		t.Errorf("want both test and regular events, got %v", seen)
	}
}

// TestUsesPeriod проверяет определение необходимости выбора периода для отчёта.
func TestUsesPeriod(t *testing.T) {
	repo := service_mock.NewMockReportProvider(t)
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{Role: auth.RoleEditor},
	)
	repo.EXPECT().
		GetByName(ctx, "r").
		Return(&models.Report{DSLUsesPeriod: true}, nil)

	svc := &Report{repo: repo}

	got, err := svc.UsesPeriod(ctx, "r")
	if err != nil || !got {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

func TestViewerCannotRunHiddenReport(t *testing.T) {
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{Role: auth.RoleViewer},
	)
	svc := &Report{}
	_, err := svc.UsesPeriod(ctx, "r")
	require.ErrorIs(t, err, models.ErrNotFound)
	require.ErrorIs(
		t,
		svc.GenerateReportByName(ctx, "r", &models.Chat{}, ""),
		models.ErrNotFound,
	)
}

func TestReportParametersRequirePersonalAccount(t *testing.T) {
	t.Parallel()

	ctx := auth.WithPrincipal(t.Context(), auth.Principal{Role: auth.RoleAdmin})
	repo := service_mock.NewMockReportProvider(t)
	repo.EXPECT().GetByName(ctx, "r").Return(&models.Report{
		DSLUsesPeriod: true,
		DSL: []byte(`{"schema_version":2,"parameters":[
			{"name":"region","type":"string","required":true}
		]}`),
	}, nil).Times(4)
	repo.EXPECT().LoadPaged(ctx, 1, true).
		Return([]models.ReportForTgLK{{Name: "r"}}, 1, nil)

	svc := &Report{repo: repo}
	list, err := svc.LoadReportsWithPagination(ctx)
	require.NoError(t, err)
	require.Len(t, list.Reports, 1)
	require.Equal(t, "r", list.Reports[0].Name)

	_, err = svc.UsesPeriod(ctx, "r")
	require.ErrorIs(t, err, ErrReportRequiresRequest)

	chat := &models.Chat{ChatID: 1}
	require.ErrorIs(
		t,
		svc.GenerateReportByName(ctx, "r", chat, ""),
		ErrReportRequiresRequest,
	)
	require.ErrorIs(
		t,
		svc.GenerateTestReportByName(ctx, "r", chat, ""),
		ErrReportRequiresRequest,
	)
	require.ErrorIs(
		t,
		svc.GenerateAndSendReportByName(ctx, "r"),
		ErrReportRequiresRequest,
	)
}

func TestReportListByAccountRole(t *testing.T) {
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin} {
		t.Run(role, func(t *testing.T) {
			ctx := auth.WithPrincipal(t.Context(), auth.Principal{Role: role})
			repo := service_mock.NewMockReportProvider(t)
			repo.EXPECT().LoadPaged(ctx, 1, role != auth.RoleViewer).
				Return([]models.ReportForTgLK{{Name: "r"}}, 1, nil)

			svc := &Report{repo: repo}
			_, err := svc.LoadReportsWithPagination(ctx)
			require.NoError(t, err)
		})
	}
}

func TestCronSwitchRejectsRevokedDeliveryPermission(t *testing.T) {
	ctx := auth.WithPrincipal(t.Context(), deliveryActor)
	svc := &Report{
		lookup: func(_ context.Context, id int64) (auth.Principal, error) {
			require.Equal(t, testTGID, id)

			return auth.Principal{
				AccountID: deliveryActor.AccountID,
				Role:      auth.RoleEditor,
			}, nil
		},
	}
	require.ErrorIs(
		t,
		svc.SetCronRunning(ctx, testTGID, true),
		auth.ErrInvalidCredentials,
	)
}
