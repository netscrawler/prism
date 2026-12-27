package models

import (
	"time"

	"github.com/google/uuid"
)

// RunKind указывает способ запуска отчёта.
type RunKind string

// Способы запуска различают расписание, ручной запуск и проверку.
const (
	// RunKindCron — запуск по расписанию.
	RunKindCron RunKind = "cron"
	// RunKindManual — ручной запуск.
	RunKindManual RunKind = "manual"
	// RunKindTelegram — получение отчёта через Telegram-бота.
	RunKindTelegram RunKind = "telegram"
	// RunKindTest — пробный запуск.
	RunKindTest RunKind = "test"
	// RunKindWeb — разовая генерация для скачивания.
	RunKindWeb RunKind = "web"
	// RunKindPublic — запрос по публичной ссылке.
	RunKindPublic RunKind = "public"
	// RunKindPreview — предпросмотр узла из переданного DSL.
	RunKindPreview RunKind = "preview"
	// RunKindView — запрос живого дашборда.
	RunKindView RunKind = "view"
)

// RunStatus описывает результат запуска отчёта.
type RunStatus string

// Статусы фиксируют итог попытки сформировать и отправить отчёт.
const (
	// RunStatusSuccess — успешный запуск.
	RunStatusSuccess RunStatus = "succeeded"
	// RunStatusSkipped — запуск без отправки отчёта.
	RunStatusSkipped RunStatus = "skipped"
	// RunStatusFailed — запуск с ошибкой.
	RunStatusFailed RunStatus = "failed"
	// RunStatusPartial — запуск с частичным успехом.
	RunStatusPartial RunStatus = "partial"
	// RunStatusInterrupted — прерванный запуск.
	RunStatusInterrupted RunStatus = "interrupted"
	// RunStatusCancelled — отменённый запуск.
	RunStatusCancelled RunStatus = "cancelled"
)

// Причины пропуска описывают результат оценки отчёта.
const (
	// RunReasonDuplicate обозначает повтор данных прошлого успешного запуска.
	RunReasonDuplicate = "duplicate"
	// RunReasonEvaluate обозначает отрицательное условие отчёта.
	RunReasonEvaluate = "evaluate"
)

// Run содержит запись о запуске отчёта. Пустые Reason, Error и DataHash хранятся в БД как NULL.
type Run struct {
	// ID связывает журнал и исполнение графа.
	ID uuid.UUID
	// ReportName — системное имя отчёта.
	ReportName string
	ReportID   uuid.UUID
	// Kind — способ запуска.
	Kind RunKind
	// Status — итог запуска.
	Status    RunStatus
	CreatedAt time.Time
	ErrorCode string
	// Reason — причина пропуска или другой особый результат.
	Reason string
	// Error — текст ошибки запуска.
	Error string
	// DataHash — хэш данных отчёта для обнаружения повторов.
	DataHash string
	// ChatID — идентификатор чата назначения, если применимо.
	ChatID *int64
	// StartedAt — время начала запуска.
	StartedAt time.Time
	// FinishedAt — время завершения запуска.
	FinishedAt time.Time
	// Nodes содержит только метаданные узлов графа.
	Nodes []RunNodeTelemetry
}

// IsFailure отмечает статусы сбоя, включая частичный и прерванный запуск.
func (s RunStatus) IsFailure() bool {
	return s == RunStatusFailed || s == RunStatusPartial ||
		s == RunStatusInterrupted
}

// RunNodeTelemetry хранит метаданные узла без содержимого таблиц и файлов.
type RunNodeTelemetry struct {
	FailedFormat  string            `json:"failed_format,omitempty"`
	MissingColumn string            `json:"missing_column,omitempty"`
	NodeID        string            `json:"node_id"`
	Component     string            `json:"component"`
	State         string            `json:"state"`
	StartedAt     *time.Time        `json:"started_at,omitempty"`
	DurationMS    int64             `json:"duration_ms"`
	Tables        []RunNodeTable    `json:"tables,omitempty"`
	Artifacts     []RunNodeArtifact `json:"artifacts,omitempty"`
	Code          string            `json:"code,omitempty"`
	Message       string            `json:"message,omitempty"`
}

// RunNodeTable описывает размер выходной таблицы.
type RunNodeTable struct {
	Name string `json:"name"`
	Rows int    `json:"rows"`
}

// RunNodeArtifact описывает размер выходного файла в байтах.
type RunNodeArtifact struct {
	Name string `json:"name"`
	Size int    `json:"size"`
}
