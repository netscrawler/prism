package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"text/template"

	"prism/internal/export/layout"

	"github.com/google/uuid"
)

// PublicOutput определяет разрешённый выход одного публичного запроса.
type PublicOutput struct {
	NodeID string        `json:"node_id"`
	Format layout.Format `json:"format"`
}

// Report содержит настройки сбора, обработки, экспорта и доставки отчёта.
type Report struct {
	ID       uuid.UUID `json:"-"`
	Revision int64     `json:"-"`
	// RunID связывает исполнение графа с записью в журнале.
	RunID uuid.UUID `json:"-"`
	// DSL содержит исходное определение отчёта v2.
	DSL json.RawMessage `json:"-"`
	// DSLUsesPeriod задаёт признак периода для определения v2.
	DSLUsesPeriod bool `json:"-"`

	// DatasetActor задаёт автора версии для источников набора при публичном запуске.
	DatasetActor uuid.UUID `json:"-"`
	// PublicOutputs ограничивает экспорт выбранными парами узла и формата.
	PublicOutputs []PublicOutput `json:"-"`
	// PublicLegacy сохраняет выдачу первого файла для старой ссылки.
	PublicLegacy bool `json:"-"`

	// Name — системное имя отчёта.
	Name string `json:"name"`
	// Title — название отчёта для пользователя.
	Title string `json:"title"`

	// Recipients — адресаты доставки.
	Recipients []Recipient `json:"recipients"`
	// Evaluation — условие отправки отчёта.
	Evaluation string `json:"evaluation"`
	// Active — разрешён ли запуск отчёта.
	Active bool `json:"active"`
	// Dedup — пропускать ли повторную отправку неизменившихся данных по расписанию.
	Dedup bool `json:"dedup,omitempty"`
	// DefaultPeriod — период выгрузки по умолчанию.
	DefaultPeriod PeriodName `json:"default_period,omitempty"`

	// IgnoreEvaluate — игнорировать условие отправки при пробном запуске администратора; значение не сохраняется.
	IgnoreEvaluate bool `json:"-"`

	// Period — период выгрузки текущего запуска; пустое значение использует [Report.DefaultPeriod].
	Period PeriodName `json:"-"`
}

// UsesPeriod сообщает, нужно ли выбирать период отчёта.
func (r Report) UsesPeriod() bool {
	return r.DSLUsesPeriod
}

// ReportInfo содержит сводку настроек отчёта для отображения.
type ReportInfo struct {
	Restricted bool
	ID         uuid.UUID
	Revision   int64
	UsesPeriod bool
	// Name — системное имя отчёта.
	Name string
	// Title — название отчёта.
	Title string

	// Recipients — имена адресатов.
	Recipients []string

	// Evaluation — условие отправки.
	Evaluation string

	// LinkedCron — связанные расписания.
	LinkedCron []string

	// NextCron — время следующего запуска по расписанию.
	NextCron string
}

// String форматирует сводку отчёта, экранируя HTML в строковых значениях.
func (r ReportInfo) String() string {
	funcMap := template.FuncMap{
		"html": func(v any) string {
			return html.EscapeString(fmt.Sprint(v))
		},
	}

	tmpl, err := template.New("report_info").
		Funcs(funcMap).
		Parse(reportInfoStringTemplate)
	if err != nil {
		return fmt.Sprintf("Error parsing report info template: %v", err)
	}

	var buf bytes.Buffer

	if err := tmpl.Execute(&buf, r); err != nil {
		return fmt.Sprintf("Error rendering report info template: %v", err)
	}

	return buf.String()
}

// RecipientType задаёт канал доставки отчёта.
type RecipientType string

// Типы адресатов задают каналы доставки отчёта.
const (
	// EmailRecipient — доставка по электронной почте.
	EmailRecipient = "email"
	// TelegramRecipient — доставка через Telegram.
	TelegramRecipient = "tg"
	// SambaRecipient — доставка на SMB-ресурс.
	SambaRecipient = "smb"
	// MaxRecipient — доставка через Max.
	MaxRecipient = "max"
)

// Recipient содержит настройки доставки отчёта одному адресату.
type Recipient struct {
	// Name — имя адресата.
	Name string `json:"name"`
	// Config — общие настройки канала доставки.
	Config json.RawMessage `json:"config"`
	// RemotePath — путь назначения на удалённом ресурсе.
	RemotePath *string `json:"remote_path,omitempty"`
	// Chat — чат назначения.
	Chat *Chat `json:"chat,omitempty"`
	// ThreadID — тема чата назначения.
	ThreadID *int `json:"thread_id,omitempty"`
	// Email — шаблон письма.
	Email *EmailTemplate `json:"email,omitempty"`
	// Type — тип канала доставки.
	Type RecipientType `json:"type"`

	// NeedDeleteAfterEndOfDay — удалять ли отправленное сообщение в конце дня.
	NeedDeleteAfterEndOfDay bool `json:"need_delete_after_end_of_day"`
}

// String форматирует сведения об адресате, экранируя HTML.
func (r Recipient) String() string {
	funcMap := template.FuncMap{
		"html": func(v any) string {
			return html.EscapeString(fmt.Sprint(v))
		},
	}

	tmpl, err := template.New("recipient").
		Funcs(funcMap).
		Parse(recipientStringTemplate)
	if err != nil {
		return fmt.Sprintf("Error parsing recipient template: %v", err)
	}

	var buf bytes.Buffer

	if err := tmpl.Execute(&buf, r); err != nil {
		return fmt.Sprintf("Error rendering recipient template: %v", err)
	}

	return buf.String()
}

// EmailTemplate задаёт адресатов и содержимое письма с отчётом.
type EmailTemplate struct {
	// Dest — основные получатели письма.
	Dest []string `json:"dest"`
	// Copy — получатели копии письма.
	Copy []string `json:"copy"`
	// Subject — тема письма.
	Subject string `json:"subject"`
	// Body — текст письма, если он задан.
	Body *string `json:"body,omitempty"`
}

// Типы чатов различают Telegram и Max.
const (
	// ChatTypeTg — чат Telegram.
	ChatTypeTg = "tg"
	// ChatTypeMax — чат Max.
	ChatTypeMax = "max"
)

// Chat содержит настройки чата для доставки отчёта.
type Chat struct {
	// ChatID — идентификатор чата.
	ChatID int64 `json:"chat_id"`
	// Title — название чата.
	Title *string `json:"title,omitempty"`
	// Type — тип чата в сервисе.
	Type string `json:"type"`
	// Description — описание чата.
	Description *string `json:"description,omitempty"`
	// IsActive — разрешена ли доставка в чат.
	IsActive bool `json:"is_active"`
	// ChType — тип сервиса обмена сообщениями.
	ChType string `json:"ch_type"`
}
