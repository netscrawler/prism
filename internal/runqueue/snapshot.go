package runqueue

import (
	"encoding/json"
	"errors"
	"time"

	"prism/internal/connection"
	"prism/internal/delivery/intent"
	"prism/internal/models"
	"prism/internal/pipeline"

	"github.com/google/uuid"
)

const (
	// PreviewRetention задаёт срок хранения результата от завершения запуска.
	PreviewRetention = time.Hour
)

// SourceSample привязывает выборку к редактору и проверенным при исполнении данным.
type SourceSample struct {
	Mode        string    `json:"mode"`
	SessionID   uuid.UUID `json:"session_id"`
	DraftID     uuid.UUID `json:"draft_id"`
	AccountID   uuid.UUID `json:"-"`
	Fingerprint [32]byte  `json:"-"`
}

// SampleInput указывает на выборку источника в проверенном контексте.
type SampleInput struct {
	RunID uuid.UUID
	Scope SourceSample
}

// PreparedRun содержит отчёт и данные графа, закреплённые на старте.
type PreparedRun struct {
	SampleInputs map[string]SampleInput
	Report       *models.Report
	Graph        *pipeline.Snapshot
	RecipientIDs []int32
	Destinations *intent.Destinations
	TelegramChat *int64
	FileOnly     bool
	PreviewNode  string
	Sample       *SourceSample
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
	Sample            *SourceSample              `json:"sample,omitempty"`
	SampleRuns        map[string]uuid.UUID       `json:"sample_runs,omitempty"`
	VersionAuthorID   uuid.UUID                  `json:"version_author_id,omitzero"`
	DraftID           uuid.UUID                  `json:"draft_id,omitzero"`
	ReportID          uuid.UUID                  `json:"report_id,omitzero"`
	ReportName        string                     `json:"report_name"`
	ReportVersion     int32                      `json:"report_version,omitzero"`
	Revision          int64                      `json:"report_revision,omitzero"`
	DSL               json.RawMessage            `json:"dsl,omitempty"`
	Scripts           map[string]string          `json:"scripts"`
	Recipients        []models.Recipient         `json:"recipients"`
	RecipientIDs      []int32                    `json:"recipient_ids,omitempty"`
	DestinationStamps map[int32]string           `json:"destination_stamps,omitempty"`
	ChatIDs           []int32                    `json:"chat_ids,omitempty"`
	RecipientVersion  string                     `json:"recipient_version,omitempty"`
	TelegramChat      *int64                     `json:"telegram_chat_id,omitempty"`
	DraftTitle        string                     `json:"draft_title,omitempty"`
	DraftDSL          string                     `json:"draft_dsl,omitempty"`
	FileOnly          bool                       `json:"file_only,omitempty"`
	ExportNodes       []string                   `json:"export_nodes"`
	PreviewNode       string                     `json:"preview_node,omitempty"`
	ViewNode          string                     `json:"view_node,omitempty"`
	OptionsParam      string                     `json:"options_param,omitempty"`
	Channel           string                     `json:"channel"`
	RunTime           time.Time                  `json:"run_time"`
	Timezone          string                     `json:"timezone"`
	Period            *models.ResolvedPeriod     `json:"period,omitempty"`
	Params            json.RawMessage            `json:"params"`
	Connections       []ConnectionStamp          `json:"connections"`
	Secrets           map[string]DependencyStamp `json:"secrets"`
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

// EmailRecipient формирует единственного получателя личного письма.
func EmailRecipient(address string) models.Recipient {
	return models.Recipient{
		Name: "Email",
		Type: models.EmailRecipient,
		Email: &models.EmailTemplate{
			Dest:    []string{address},
			Subject: "Отчёт Prism",
		},
	}
}

// Destinations возвращает метки только для рассылки получателям отчёта.
func (s *Snapshot) Destinations() *intent.Destinations {
	if s.TelegramChat != nil || s.FileOnly || s.RecipientVersion != "" {
		return nil
	}

	return &intent.Destinations{Stamps: s.DestinationStamps}
}
