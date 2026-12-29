package dto

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"time"

	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
)

type RunRequest struct {
	RecipientVersion RunValue[string]                     `json:"recipient_version"`
	DeliveryVersion  RunValue[string]                     `json:"delivery_version"`
	Mode             string                               `json:"mode"`
	ReportRevision   int64                                `json:"report_revision"`
	Period           RunValue[RunPeriod]                  `json:"period"`
	Params           RunValue[map[string]json.RawMessage] `json:"params"`
	ExportNodes      RunValue[[]string]                   `json:"export_nodes"`
	Destination      RunValue[*string]                    `json:"destination"`
	Confirm          RunValue[bool]                       `json:"confirm"`
}

type RunDraftRequest struct {
	Mode           string                               `json:"mode"`
	DSL            RunValue[json.RawMessage]            `json:"dsl"`
	ReportID       RunValue[uuid.UUID]                  `json:"report_id"`
	ReportRevision RunValue[int64]                      `json:"report_revision"`
	Period         RunValue[RunPeriod]                  `json:"period"`
	Params         RunValue[map[string]json.RawMessage] `json:"params"`
	ExportNodes    RunValue[[]string]                   `json:"export_nodes"`
}

type RunPreviewRequest struct {
	SampleRuns    RunValue[map[string]uuid.UUID]       `json:"sample_runs"`
	Sample        RunValue[string]                     `json:"sample"`
	SampleDraftID RunValue[uuid.UUID]                  `json:"sample_draft_id"`
	Scope         RunValue[string]                     `json:"scope"`
	Mode          string                               `json:"mode"`
	DSL           RunValue[json.RawMessage]            `json:"dsl"`
	NodeID        string                               `json:"node_id"`
	Period        RunValue[RunPeriod]                  `json:"period"`
	Params        RunValue[map[string]json.RawMessage] `json:"params"`
}

type RunPreviewLayoutRequest struct {
	NodeID string           `json:"node_id"`
	Title  RunValue[string] `json:"title"`
	Layout json.RawMessage  `json:"layout"`
}

type RunPeriod struct {
	Preset RunValue[*string] `json:"preset"`
	From   RunValue[*string] `json:"from"`
	To     RunValue[*string] `json:"to"`
}

// Request преобразует параметры периода в период запуска.
func (period RunPeriod) Request() *models.PeriodRequest {
	return &models.PeriodRequest{
		Preset: period.Preset.value,
		From:   period.From.value,
		To:     period.To.value,
	}
}

// RunValue отличает отсутствующее поле от нулевого значения и отклоняет null.
type RunValue[T any] struct {
	value T
	set   bool
}

func (v *RunValue[T]) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("null")) {
		return errors.New("null is not allowed in a run request")
	}

	v.set = true

	return jsonv2.Unmarshal(raw, &v.value, jsonv2.RejectUnknownMembers(true))
}

// IsSet сообщает, присутствовало ли поле в запросе.
func (v RunValue[T]) IsSet() bool { return v.set }

// Value возвращает декодированное значение поля.
func (v RunValue[T]) Value() T { return v.value }

type AcceptedRun struct {
	RunID     uuid.UUID `json:"run_id"`
	StatusURL string    `json:"status_url"`
}

type RunViewer struct {
	DatasetID      *uuid.UUID             `json:"dataset_id,omitempty"`
	DatasetVersion *int64                 `json:"dataset_version,omitempty"`
	DatasetName    *string                `json:"dataset_name,omitempty"`
	ID             uuid.UUID              `json:"id"`
	ReportID       *uuid.UUID             `json:"report_id"`
	ReportTitle    *string                `json:"report_title"`
	Mode           string                 `json:"mode"`
	State          models.RunStatus       `json:"state"`
	CreatedAt      time.Time              `json:"created_at"`
	StartedAt      *time.Time             `json:"started_at"`
	FinishedAt     *time.Time             `json:"finished_at"`
	Period         *models.ResolvedPeriod `json:"period"`
	ResultTables   []store.RunResultTable `json:"result_tables,omitempty"`
	Artifacts      []RunArtifact          `json:"artifacts"`
	Error          *RunJournalError       `json:"error"`
	SkipReason     *string                `json:"skip_reason"`
}

type RunFull struct {
	RunViewer

	Kind                string                     `json:"type"`
	ActorName           *string                    `json:"actor_name"`
	DocumentSource      string                     `json:"document_source"`
	PreviewNode         *string                    `json:"preview_node"`
	ArtifactsExpired    bool                       `json:"artifacts_expired"`
	DraftDSL            string                     `json:"draft_dsl,omitempty"`
	ActorID             *uuid.UUID                 `json:"actor_id"`
	ReportRevision      *int64                     `json:"report_revision"`
	ReportVersion       *int32                     `json:"report_version"`
	ScheduledAt         *time.Time                 `json:"scheduled_at"`
	DeadlineAt          *time.Time                 `json:"deadline_at"`
	CleanupObligationID *uuid.UUID                 `json:"cleanup_obligation_id,omitempty"`
	Nodes               []models.RunNodeTelemetry  `json:"nodes"`
	Deliveries          []store.RunJournalDelivery `json:"deliveries,omitzero"`
}

type RunArtifact struct {
	store.RunJournalArtifact

	DownloadURL string `json:"download_url"`
}

type RunJournalError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}
