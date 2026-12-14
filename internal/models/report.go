package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"text/template"
	"time"
)

// Report содержит настройки сбора, обработки, экспорта и доставки отчёта.
type Report struct {
	// RunID связывает исполнение графа с записью в журнале.
	RunID int64 `json:"-"`
	// DSL содержит исходное определение отчёта v2.
	DSL json.RawMessage `json:"-"`
	// DSLUsesPeriod задаёт признак периода для определения v2.
	DSLUsesPeriod bool `json:"-"`

	// Name — системное имя отчёта.
	Name string `json:"name"`
	// Title — название отчёта для пользователя.
	Title string `json:"title"`

	// Queries — источники данных отчёта.
	Queries []Card `json:"queries"`
	// Recipients — адресаты доставки.
	Recipients []Recipient `json:"recipients"`
	// Exports — форматы вывода.
	Exports []Export `json:"exports"`
	// Pipeline — этапы обработки данных, если они заданы.
	Pipeline *Pipeline `json:"pipeline,omitempty"`
	// Evaluation — условие отправки отчёта.
	Evaluation string `json:"evaluation"`
	// Active — разрешён ли запуск отчёта.
	Active bool `json:"active"`
	// AccessFromLK — доступен ли отчёт из личного кабинета.
	AccessFromLK bool `json:"access_from_lk"`
	// Dedup — пропускать ли повторную отправку неизменившихся данных по расписанию.
	Dedup bool `json:"dedup,omitempty"`
	// DefaultPeriod — период выгрузки по умолчанию.
	DefaultPeriod PeriodName `json:"default_period,omitempty"`
	// Crons — расписания запуска.
	Crons []Cron `json:"crons,omitempty"`

	// IgnoreEvaluate — игнорировать условие отправки при пробном запуске администратора; значение не сохраняется.
	IgnoreEvaluate bool `json:"-"`

	// Period — период выгрузки текущего запуска; пустое значение использует [Report.DefaultPeriod].
	Period PeriodName `json:"-"`
}

// UsesPeriod сообщает, нужно ли выбирать период отчёта.
func (r Report) UsesPeriod() bool {
	if len(r.DSL) > 0 {
		return r.DSLUsesPeriod
	}

	for _, q := range r.Queries {
		if bytes.Contains(q.RawParams, []byte("period_")) {
			return true
		}
	}

	return false
}

// Pipeline задаёт именованную последовательность обработки данных.
type Pipeline struct {
	// Name — имя пайплайна.
	Name string `json:"name"`
	// Steps — последовательные этапы обработки.
	Steps []Step `json:"steps"`
}

// Step задаёт один этап обработки данных.
type Step struct {
	// ID — идентификатор этапа.
	ID string `json:"id,omitempty"`
	// Type — тип операции обработки.
	Type string `json:"type"`
	// Script — текст исполняемого скрипта.
	Script string `json:"script,omitempty"`
	// ScriptName — имя сохранённого скрипта.
	ScriptName string `json:"script_name,omitempty"`
	// Params — параметры операции.
	Params map[string]any `json:"params,omitempty"`
}

// ReportInfo содержит сводку настроек отчёта для отображения.
type ReportInfo struct {
	// ID — идентификатор отчёта.
	ID string
	// Name — системное имя отчёта.
	Name string
	// Title — название отчёта.
	Title string

	// Queries — имена источников данных.
	Queries []string
	// Recipients — имена адресатов.
	Recipients []string
	// Exports — названия форматов вывода.
	Exports []string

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

// Типы источников задают поддерживаемые системы сбора данных.
const (
	// CollectTypeMetabase — карточка Metabase.
	CollectTypeMetabase = "mb"
	// CollectTypeAppMetrica — отчёт AppMetrica.
	CollectTypeAppMetrica = "appmetrica"
	// CollectTypeJIRA — запрос Jira.
	CollectTypeJIRA = "jira"
	// CollectTypePostgres — запрос PostgreSQL.
	CollectTypePostgres = "pg"
	// CollectTypePrometheus — запрос Prometheus.
	CollectTypePrometheus = "prom"
	// CollectTypeGrafanaAlerts — оповещения Grafana.
	CollectTypeGrafanaAlerts = "grafana_alerts"
	// CollectTypeZabbix — данные Zabbix.
	CollectTypeZabbix = "zabbix"
	// CollectTypeHTTP — HTTP-источник.
	CollectTypeHTTP = "http"
)

// Card описывает запрос к источнику данных отчёта.
type Card struct {
	// CardUUID — идентификатор карточки Metabase.
	CardUUID string `json:"card_uuid"`
	// Title — название запроса.
	Title string `json:"title"`
	// RawParams — исходные JSON-параметры запроса.
	RawParams json.RawMessage `json:"-"`
	// Params — вычисленные параметры запроса.
	Params map[string]string `json:"params"`
	// Type — тип источника данных.
	Type string `json:"type"`
	// Query — текст запроса.
	Query string `json:"query"`
	// Options — дополнительные настройки источника.
	Options json.RawMessage `json:"options,omitempty"`
	// Secret — имя секрета для подключения.
	Secret string `json:"secret,omitempty"`
}

// ToString возвращает пустое представление карточки.
func (c *Card) ToString(_ string) string {
	return ""
}

// GetFullURL возвращает публичный URL карточки Metabase.
func (c *Card) GetFullURL(baseURL string) string {
	bURL := strings.TrimRight(baseURL, "/")

	return fmt.Sprintf("%s/public/question/%s", bURL, c.CardUUID)
}

// Evaluator вычисляет выражения параметров запроса для заданного интервала.
type Evaluator interface {
	// EvalStr вычисляет строковое выражение для интервала от from до to.
	EvalStr(
		ctx context.Context,
		expr string,
		from, to time.Time,
	) (string, error)
}

// ResolveParams вычисляет параметры запроса и объединяет ошибки вычисления.
func (c *Card) ResolveParams(
	ctx context.Context,
	eval Evaluator,
	from, to time.Time,
) error {
	var params map[string]string

	c.Params = make(map[string]string)

	err := json.Unmarshal(c.RawParams, &params)
	if err != nil {
		return err
	}

	var evErr error

	for k, v := range params {
		q, err := eval.EvalStr(ctx, v, from, to)
		if err != nil {
			evErr = errors.Join(evErr, err)
		}

		c.Params[k] = q
	}

	return evErr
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

// Template содержит сохранённый шаблон экспорта отчёта.
type Template struct {
	// ID — идентификатор шаблона.
	ID int `json:"id"`
	// Title — название шаблона.
	Title string `json:"title"`
	// Type — тип шаблона.
	Type string `json:"type"`
	// TemplateText — текст шаблона.
	TemplateText string `json:"template_text"`
}

// Cron содержит расписание запуска отчёта.
type Cron struct {
	// Name — имя расписания.
	Name string `json:"name"`
	// Cron — cron-выражение запуска.
	Cron string `json:"cron"`
	// Description — описание расписания.
	Description string `json:"description"`
	// IsActive — включено ли расписание.
	IsActive bool `json:"is_active"`
	// EventType — тип создаваемого события.
	EventType int `json:"event_type"`
}

// Export задаёт формат и настройки экспорта отчёта.
type Export struct {
	// Format — формат выходного файла.
	Format reportFormat `json:"format"`
	// Template — шаблон вывода, если он задан.
	Template *Template `json:"template,omitempty"`
	// FileName — имя выходного файла, если оно задано.
	FileName *string `json:"file_name,omitempty"`
	// Order — порядок столбцов для листов таблицы.
	Order map[string][]string `json:"order,omitempty"`
}

// String форматирует настройки экспорта по текстовому шаблону.
func (e Export) String() string {
	tmpl, err := template.New("export").
		Parse(exportStringTemplate)
	if err != nil {
		return fmt.Sprintf("Error parsing export template: %v", err)
	}

	var buf bytes.Buffer

	if err := tmpl.Execute(&buf, e); err != nil {
		return fmt.Sprintf("Error rendering export template: %v", err)
	}

	return buf.String()
}
