package runqueue

import (
	"encoding/json"
	"errors"
	"time"

	"support_bot/internal/connection"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"

	"github.com/google/uuid"
)

const (
	// PreviewRetention задаёт срок хранения результата от завершения запуска.
	PreviewRetention = time.Hour
)

// PreparedRun содержит отчёт и данные графа, закреплённые на старте.
type PreparedRun struct {
	Report       *models.Report
	Graph        *pipeline.Snapshot
	RecipientIDs []int32
	TelegramChat *int64
	FileOnly     bool
	PreviewNode  string
}

var (
	// ErrDependencyChanged означает, что подключение или секрет снимка изменился или удалён.
	ErrDependencyChanged = errors.New("run dependency changed")
	// ErrInvalidSnapshot означает, что сохранённые параметры запуска нечитаемы.
	ErrInvalidSnapshot = errors.New("invalid run snapshot")
)

// BotSnapshot сохраняет параметры запуска, выбранные в Telegram.
type BotSnapshot struct {
	Period models.PeriodName `json:"period,omitempty"`
	ChatID *int64            `json:"telegram_chat_id,omitempty"`
}

// DependencyStamp идентифицирует конкретную версию сущности без её настроек.
type DependencyStamp struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
}

// ConnectionStamp сохраняет ключ поиска и версию установленного подключения.
type ConnectionStamp struct {
	DependencyStamp

	Kind connection.Kind `json:"kind"`
	Name string          `json:"name"`
}

// Snapshot содержит зафиксированные параметры запуска. Автор хранится в строке runs.
type Snapshot struct {
	ReportID      uuid.UUID                  `json:"report_id"`
	ReportName    string                     `json:"report_name"`
	ReportVersion int32                      `json:"report_version"`
	Revision      int64                      `json:"report_revision"`
	DSL           json.RawMessage            `json:"dsl"`
	Scripts       map[string]string          `json:"scripts"`
	Recipients    []models.Recipient         `json:"recipients"`
	RecipientIDs  []int32                    `json:"recipient_ids,omitempty"`
	ChatIDs       []int32                    `json:"chat_ids,omitempty"`
	TelegramChat  *int64                     `json:"telegram_chat_id,omitempty"`
	FileOnly      bool                       `json:"file_only,omitempty"`
	ExportNodes   []string                   `json:"export_nodes"`
	PreviewNode   string                     `json:"preview_node,omitempty"`
	ViewNode      string                     `json:"view_node,omitempty"`
	OptionsParam  string                     `json:"options_param,omitempty"`
	Channel       string                     `json:"channel"`
	RunTime       time.Time                  `json:"run_time"`
	Timezone      string                     `json:"timezone"`
	Period        *models.ResolvedPeriod     `json:"period,omitempty"`
	Params        json.RawMessage            `json:"params"`
	Connections   []ConnectionStamp          `json:"connections"`
	Secrets       map[string]DependencyStamp `json:"secrets"`
}

// TelegramRecipient формирует получателя для личного чата автора запуска.
func TelegramRecipient(chatID int64) models.Recipient {
	return models.Recipient{
		Name: "Telegram",
		Type: models.TelegramRecipient,
		Chat: &models.Chat{
			ChatID:   chatID,
			Type:     "private",
			IsActive: true,
			ChType:   models.ChatTypeTg,
		},
	}
}
