package orchestrator

import (
	"context"
	"errors"
	"testing"

	"support_bot/internal/delivery"
	"support_bot/internal/delivery/intent"
	"support_bot/internal/delivery/outcome"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestRunOutcome(t *testing.T) {
	renderErr := errors.New("export failed")
	sendErr := errors.New("delivery failed")

	for _, tt := range []struct {
		name     string
		kind     models.RunKind
		fileOnly bool
		effects  runEffects
		want     models.RunStatus
	}{
		{"file", models.RunKindWeb, true, runEffects{publishedArtifacts: 1}, models.RunStatusSuccess},
		{"file without artifacts", models.RunKindWeb, true, runEffects{}, models.RunStatusFailed},
		{
			"test file with failed export", models.RunKindTest, true,
			runEffects{publishedArtifacts: 1, outputErr: renderErr},
			models.RunStatusPartial,
		},
		{
			"Telegram success", models.RunKindTelegram, false,
			runEffects{deliveryConfirmed: true},
			models.RunStatusSuccess,
		},
		{
			"test Telegram with failed export", models.RunKindTest, false,
			runEffects{deliveryConfirmed: true, outputErr: renderErr},
			models.RunStatusPartial,
		},
		{
			"files and some export errors with no delivery", models.RunKindManual, false,
			runEffects{publishedArtifacts: 2, outputErr: renderErr, deliveryErr: sendErr},
			models.RunStatusFailed,
		},
		{
			"confirmed partial delivery", models.RunKindTelegram, false,
			runEffects{deliveryConfirmed: true, deliveryErr: sendErr},
			models.RunStatusPartial,
		},
		{
			"dashboard only", models.RunKindManual, false,
			runEffects{dashboardSaved: true},
			models.RunStatusSuccess,
		},
		{
			"dashboard and all deliveries failed", models.RunKindCron, false,
			runEffects{dashboardSaved: true, deliveryErr: sendErr},
			models.RunStatusPartial,
		},
		{
			"dashboard not a useful Telegram result", models.RunKindTelegram, false,
			runEffects{dashboardSaved: true, deliveryErr: sendErr},
			models.RunStatusFailed,
		},
		{
			"unknown with confirmed delivery and dashboard", models.RunKindCron, false,
			runEffects{dashboardSaved: true, deliveryConfirmed: true, deliveryErr: outcome.ErrUnknown},
			models.RunStatusInterrupted,
		},
		{
			"journal failure", models.RunKindManual, false,
			runEffects{deliveryConfirmed: true, deliveryErr: intent.ErrJournal},
			models.RunStatusInterrupted,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.effects.status(tt.kind, tt.fileOnly))
		})
	}
}

func TestOrchestratorRunDeliveryOutcomeKeepsSingleAttempt(t *testing.T) {
	sendErr := errors.New("delivery failed")

	for _, tt := range []struct {
		name      string
		firstErr  error
		secondErr error
		want      models.RunStatus
	}{
		{"files without delivery", sendErr, sendErr, models.RunStatusFailed},
		{"partial delivery", sendErr, nil, models.RunStatusPartial},
		{"unknown before a confirmed delivery", outcome.ErrUnknown, nil, models.RunStatusInterrupted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, _ := newRunOrch(t, nil)

			o.gen = resultGenerator{generator.Result{
				Approved: true,
				Files: []models.Data{
					models.NewArtifactData(
						layout.FormatCSV,
						"out.csv",
						[]byte("row"),
					),
				},
				Pipeline: &pipeline.Result{
					FinalTables: map[string]*table.Table{"q1": &sourceTable},
					OutputErrors: []*pipeline.NodeError{
						{NodeID: "export", Code: document.RenderFailed},
					},
				},
			}}

			var attempts []string

			sender := intentSMBFunc(
				func(_ context.Context, address string, _ models.Data) error {
					attempts = append(attempts, address)
					if address == "first" {
						return tt.firstErr
					}

					return tt.secondErr
				},
			)

			o.snd = delivery.NewDispatcher(nil, sender, nil, nil)

			run := o.generateAndDeliver(
				t.Context(),
				goodReport(smbRcpt("first"), smbRcpt("other")),
				models.RunKindManual,
				nil,
				nil,
			)
			require.Equal(t, tt.want, run.Status)
			require.Empty(t, run.DataHash)
			require.Equal(t, []string{"first", "other"}, attempts)
		})
	}
}
