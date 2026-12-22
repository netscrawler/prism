package dto

import (
	"encoding/json"
)

type AuditList struct {
	Items json.RawMessage `json:"items"`
	Total int64           `json:"total"`
}
