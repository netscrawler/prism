package dto

import (
	"encoding/json"

	"prism/internal/auth"
	"prism/internal/connection"

	"github.com/google/uuid"
)

type ConnectionRequest struct {
	Postgres       *connection.PostgresInput  `json:"postgres"`
	Name           string                     `json:"name"`
	Kind           connection.Kind            `json:"kind"`
	Properties     map[string]json.RawMessage `json:"properties"`
	Secrets        map[string]json.RawMessage `json:"secrets"`
	HTTPCredential *connection.HTTPCredential `json:"http_credential"`
}

type ConnectionResponse struct {
	Postgres       *connection.PostgresDetail `json:"postgres,omitempty"`
	HTTPCredential *connection.CredentialLink `json:"http_credential,omitempty"`
	Actions        auth.ObjectActions         `json:"actions"`
	ID             uuid.UUID                  `json:"id"`
	Name           string                     `json:"name"`
	Kind           connection.Kind            `json:"kind"`
	Source         connection.Mode            `json:"source"`
	Revision       int64                      `json:"revision,omitempty"`
	UpdatedAt      string                     `json:"updated_at,omitempty"`
	Properties     map[string]any             `json:"properties"`
	Secrets        map[string]bool            `json:"secrets"`
}

type ConnectionDetail struct {
	ConnectionResponse

	Usages []ConnectionUsage `json:"usages"`
	RunIDs []uuid.UUID       `json:"run_ids,omitempty"`
}

type UpdatedConnection struct {
	ConnectionResponse

	Affected []ConnectionUsage `json:"affected_reports"`
}

type ConnectionUsage struct {
	ID       uuid.UUID `json:"report_id"`
	Name     string    `json:"report_name"`
	Archived bool      `json:"archived"`
	NodeIDs  []string  `json:"node_ids"`
}

type ConnectionCheckResponse struct {
	OK        bool                  `json:"ok"`
	LatencyMS int64                 `json:"latency_ms"`
	Error     *ConnectionCheckError `json:"error,omitempty"`
}

type ConnectionCheckError struct {
	Code    connection.CheckError `json:"code"`
	Message string                `json:"message"`
}

func ConnectionFrom(detail connection.Detail) ConnectionResponse {
	item := ConnectionResponse{
		Postgres:       detail.Postgres,
		HTTPCredential: detail.HTTPCredential,
		Actions:        auth.NewObjectActions(detail.Mask, detail.CanManage),
		ID:             detail.ID,
		Name:           detail.Name,
		Kind:           detail.Kind,
		Source:         detail.Source,
		Revision:       detail.Revision,
		Properties:     detail.Properties,
		Secrets:        detail.Secrets,
	}

	if detail.UpdatedAt.Valid {
		item.UpdatedAt = detail.UpdatedAt.Time.UTC().Format(TimeLayout)
	}

	return item
}

func ConnectionUsages(usages []connection.Usage) []ConnectionUsage {
	items := make([]ConnectionUsage, 0, len(usages))
	for _, usage := range usages {
		nodes := usage.NodeIDs
		if nodes == nil {
			nodes = []string{}
		}

		items = append(items, ConnectionUsage{
			ID:       usage.ReportID,
			Name:     usage.ReportName,
			Archived: usage.Archived,
			NodeIDs:  nodes,
		})
	}

	return items
}
