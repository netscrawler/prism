package service

import (
	"context"
	"encoding/json"
	"strings"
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
func TestValidateExport(t *testing.T) {
	v := NewReportValidation()
	ctx := context.Background()

	cases := []struct {
		// name задаёт название тестового сценария.
		name string
		// export задаёт формат и настройки проверяемого экспорта.
		export models.Export
		// wantErr задаёт ожидаемую ошибку.
		wantErr bool
	}{
		{
			"csv: имя файла указано — ошибки нет",
			models.Export{Format: models.ReportFormatCsv, FileName: new("f")},
			false,
		},
		{
			"csv: имя файла не указано — ошибка",
			models.Export{Format: models.ReportFormatCsv},
			true,
		},
		{
			"html: шаблон указан — ошибки нет",
			models.Export{
				Format:   models.ReportFormatHTML,
				FileName: new("f"),
				Template: &models.Template{TemplateText: "<p>x</p>"},
			},
			false,
		},
		{
			"html: шаблон не указан — ошибка",
			models.Export{Format: models.ReportFormatHTML, FileName: new("f")},
			true,
		},
		{
			"html: текст шаблона пустой — ошибка",
			models.Export{
				Format:   models.ReportFormatHTML,
				FileName: new("f"),
				Template: &models.Template{},
			},
			true,
		},
		{
			"text: имя файла не обязательно — ошибки нет",
			models.Export{
				Format:   models.ReportFormatText,
				Template: &models.Template{TemplateText: "x"},
			},
			false,
		},
		{
			"неподдерживаемый формат — ошибка",
			models.Export{Format: "carrier_pigeon"},
			true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			report := baseReport()

			report.Exports = []models.Export{c.export}

			err := v.Validate(ctx, report)
			if (err != nil) != c.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}

// TestValidateDefaultPeriod проверяет допустимые значения периода отчёта.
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
func TestValidateHTTPCard(t *testing.T) {
	v := NewReportValidation()

	for _, c := range []struct {
		// name задаёт название тестового сценария.
		name string
		// uuid задаёт идентификатор тестовой карточки.
		uuid string
		// options задаёт настройки тестовой карточки.
		options string
		wantErr string // подстрока ошибки; пусто — ошибки нет
	}{
		{"имя источника", "billing", "", ""},
		{"url", "https://api.example.com/v1", `{"format":"csv"}`, ""},
		{"пустой card_uuid", "", "", "card_uuid is empty"},
		{"ftp", "ftp://x", "", "ftp://x"},
		{"url без host", "https://", "", "https://"},
		{"неизвестная опция", "billing", `{"fromat":"csv"}`, "fromat"},
		{"format вне списка", "billing", `{"format":"html"}`, "html"},
		{"xlsx с листом", "billing", `{"format":"xlsx","sheet":"Data"}`, ""},
		{"auth вне списка", "billing", `{"auth":"digest"}`, "digest"},
		{"header без auth_header", "billing", `{"auth":"header"}`, ""},
		{"header с auth_header", "billing", `{"auth":"header","auth_header":"X-Key"}`, ""},
		{"options не объект", "billing", `[1]`, "invalid options"},
	} {
		r := baseReport()

		r.Queries = []models.Card{{
			Title:    "q",
			Type:     models.CollectTypeHTTP,
			CardUUID: c.uuid,
			Options:  json.RawMessage(c.options),
		}}

		err := v.Validate(context.Background(), r)

		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error: %v", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: err = %v, want substring %q", c.name, err, c.wantErr)
		}
	}
}
