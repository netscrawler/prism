package dto

import (
	"prism/internal/auth"

	"github.com/google/uuid"
)

type SecretCreateRequest struct {
	Name  string `json:"name"`
	Host  string `json:"host"`
	Value string `json:"value"`
}

type SecretReplaceRequest struct {
	Host  string `json:"host"`
	Value string `json:"value"`
}

type SecretResponse struct {
	Actions   auth.ObjectActions `json:"actions"`
	ID        uuid.UUID          `json:"id"`
	Name      string             `json:"name"`
	Host      string             `json:"host"`
	Revision  int64              `json:"revision"`
	UpdatedAt string             `json:"updated_at"`
	UpdatedBy UpdateActor        `json:"updated_by"`
	Usages    []ConnectionUsage  `json:"usages"`
	RunIDs    []uuid.UUID        `json:"run_ids,omitempty"`
}
