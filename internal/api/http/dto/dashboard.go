package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type DashboardClickRequest struct {
	RunID    RunValue[uuid.UUID] `json:"run_id"`
	ResultID RunValue[uuid.UUID] `json:"result_id"`
	BlockID  string              `json:"block_id"`
	RowIndex RunValue[int32]     `json:"row_index"`
}

type DashboardLiveRequest struct {
	Period RunValue[RunPeriod]                  `json:"period"`
	Params RunValue[map[string]json.RawMessage] `json:"params"`
}

type OutputViewRequest struct {
	DashboardLiveRequest

	ReportRevision int64 `json:"report_revision"`
}

const (
	ViewUnavailable = "unavailable"
)

type DashboardLiveResponse struct {
	GeneratedAt time.Time `json:"generated_at,omitzero"`
	Revision    int64     `json:"revision,omitempty"`
	Cached      *bool     `json:"cached,omitempty"`
	Status      string    `json:"status"`
	WaitID      string    `json:"wait_id,omitempty"`
	ResultURL   string    `json:"result_url,omitempty"`
	NoData      bool      `json:"no_data,omitempty"`
	RunID       uuid.UUID `json:"run_id,omitzero"`
}

type DashboardVersionMetadata struct {
	ReportRevision *int64          `json:"report_revision,omitempty"`
	RunID          uuid.UUID       `json:"run_id"`
	CreatedAt      time.Time       `json:"created_at"`
	Period         json.RawMessage `json:"period"`
	Params         json.RawMessage `json:"params"`
}
