package service

import (
	"context"
	"testing"

	"support_bot/internal/models"
)

// baseReport создаёт минимальный корректный отчёт для тестов проверки.
func baseReport() models.Report {
	return models.Report{
		Name:       "r1",
		Title:      "t1",
		Evaluation: "true",
	}
}

// TestValidateRecipient проверяет валидацию получателя отчета: для каждого
// типа получателя (Telegram, Max, email, SMB) на входе подаются корректные и
// заведомо неполные данные, ожидается наличие/отсутствие ошибки валидации.
func TestValidateRecipient(t *testing.T) {
	v := NewReportValidation()
	ctx := context.Background()

	cases := []struct {
		// name задаёт название тестового сценария.
		name string
		// recipient задаёт получателя, подаваемого на проверку.
		recipient models.Recipient
		// wantErr задаёт ожидаемую ошибку.
		wantErr bool
	}{
		{
			"tg: корректный чат — ошибки нет",
			models.Recipient{
				Name: "a",
				Type: models.TelegramRecipient,
				Chat: &models.Chat{ChType: models.ChatTypeTg},
			},
			false,
		},
		{
			"tg: чат не указан — ошибка",
			models.Recipient{Name: "a", Type: models.TelegramRecipient},
			true,
		},
		{
			"tg: указан чат другого типа — ошибка",
			models.Recipient{
				Name: "a",
				Type: models.TelegramRecipient,
				Chat: &models.Chat{ChType: models.ChatTypeMax},
			},
			true,
		},
		{
			"max: корректный чат — ошибки нет",
			models.Recipient{
				Name: "a",
				Type: models.MaxRecipient,
				Chat: &models.Chat{ChType: models.ChatTypeMax},
			},
			false,
		},
		{
			"email: корректный получатель — ошибки нет",
			models.Recipient{
				Name:  "a",
				Type:  models.EmailRecipient,
				Email: &models.EmailTemplate{Dest: []string{"x@y.z"}},
			},
			false,
		},
		{
			"email: шаблон не указан — ошибка",
			models.Recipient{Name: "a", Type: models.EmailRecipient},
			true,
		},
		{
			"email: получатели (dest) не указаны — ошибка",
			models.Recipient{
				Name:  "a",
				Type:  models.EmailRecipient,
				Email: &models.EmailTemplate{},
			},
			true,
		},
		{
			"smb: путь указан — ошибки нет",
			models.Recipient{
				Name:       "a",
				Type:       models.SambaRecipient,
				RemotePath: new("/x"),
			},
			false,
		},
		{
			"smb: путь не указан — ошибка",
			models.Recipient{Name: "a", Type: models.SambaRecipient},
			true,
		},
		{
			"неподдерживаемый тип получателя — ошибка",
			models.Recipient{Name: "a", Type: "carrier_pigeon"},
			true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			report := baseReport()

			report.Recipients = []models.Recipient{c.recipient}

			err := v.Validate(ctx, report)
			if (err != nil) != c.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}

// TestValidateExport проверяет валидацию описания экспорта отчета для
// разных форматов (csv, html, text): на вход подаются корректные и неполные
// конфигурации, ожидается наличие/отсутствие ошибки валидации.
func TestValidateDefaultPeriod(t *testing.T) {
	v := NewReportValidation()

	for _, c := range []struct {
		// period задаёт период тестового отчёта.
		period models.PeriodName
		// wantErr задаёт ожидаемую ошибку.
		wantErr bool
	}{{"", false}, {"yesterday", false}, {"weak", true}} {
		r := baseReport()

		r.DefaultPeriod = c.period

		err := v.Validate(context.Background(), r)
		if (err != nil) != c.wantErr {
			t.Errorf(
				"period %q: err = %v, wantErr %v",
				c.period,
				err,
				c.wantErr,
			)
		}
	}
}

// TestValidateHTTPCard проверяет URL и настройки HTTP-карточки.
