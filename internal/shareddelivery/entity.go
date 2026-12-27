// Package shareddelivery хранит общие сущности доставки и расписания ЛК.
package shareddelivery

import (
	"prism/internal/auth"
	"prism/internal/models"

	"github.com/google/uuid"
)

// Kind определяет справочник.
type Kind string

const (
	Recipient Kind = "recipient"
	Chat      Kind = "chat"
	Cron      Kind = "cron"
)

// Email содержит поля встроенного шаблона.
type Email struct {
	Dest    []string `json:"dest"`
	Copy    []string `json:"copy,omitempty"`
	Subject string   `json:"subject"`
	Body    *string  `json:"body,omitempty"`
}

type RecipientInput struct {
	Name                    string  `json:"name"`
	Type                    string  `json:"type"`
	ChatID                  *string `json:"chat_id"`
	ThreadID                *int32  `json:"thread_id"`
	NeedDeleteAfterEndOfDay *bool   `json:"need_delete_after_end_of_day"`
	RemotePath              *string `json:"remote_path"`
	Email                   *Email  `json:"email"`
}

type ChatInput struct {
	ChatID      string  `json:"chat_id"`
	Channel     string  `json:"channel"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Active      *bool   `json:"active"`
}

type CronInput struct {
	Name        string  `json:"name"`
	Cron        string  `json:"cron"`
	Description *string `json:"description"`
	Enabled     *bool   `json:"enabled"`
}

// WriteInput содержит данные справочника, выбранного маршрутом.
type WriteInput struct {
	Recipient RecipientInput
	Chat      ChatInput
	Cron      CronInput
}

// Entity содержит данные справочника и публичное состояние расписания для ЛК.
type Entity struct {
	DeliveryIssue           *DeliveryIssue          `json:"delivery_issue,omitempty"`
	Actions                 auth.ObjectActions      `json:"actions"`
	Available               *bool                   `json:"available,omitempty"`
	ID                      uuid.UUID               `json:"id"`
	Revision                int64                   `json:"revision,omitzero"`
	Name                    *string                 `json:"name,omitzero"`
	Type                    *string                 `json:"type,omitzero"`
	ChatID                  *string                 `json:"chat_id,omitzero"`
	ThreadID                *int32                  `json:"thread_id,omitzero"`
	NeedDeleteAfterEndOfDay *bool                   `json:"need_delete_after_end_of_day,omitzero"`
	RemotePath              *string                 `json:"remote_path,omitzero"`
	Email                   *Email                  `json:"email,omitzero"`
	Channel                 *string                 `json:"channel,omitzero"`
	Title                   *string                 `json:"title,omitzero"`
	Description             *string                 `json:"description,omitzero"`
	Membership              *string                 `json:"membership,omitzero"`
	Active                  *bool                   `json:"active,omitzero"`
	Cron                    *string                 `json:"cron,omitzero"`
	Enabled                 *bool                   `json:"enabled,omitzero"`
	Scheduler               *models.SchedulerStatus `json:"scheduler,omitempty"`
}

// Report — затронутый отчёт, в том числе архивный.
type Report struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Archived bool      `json:"archived"`
}

// RecipientRef — получатель с прямой ссылкой на чат.
type RecipientRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// AlertRuleRef — правило, которое защищает получателя от удаления.
type AlertRuleRef struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
}

// Usage содержит прямые и транзитивные ссылки на общую сущность.
type Usage struct {
	hiddenRules  bool
	AlertRules   []AlertRuleRef  `json:"alert_rules,omitempty"`
	AlertRuleIDs []uuid.UUID     `json:"alert_rule_ids,omitempty"`
	Incomplete   bool            `json:"incomplete"`
	Reports      []Report        `json:"reports"`
	Recipients   *[]RecipientRef `json:"recipients,omitzero"`
	RunIDs       []uuid.UUID     `json:"run_ids,omitempty"`
}
