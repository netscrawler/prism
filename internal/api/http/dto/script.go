package dto

import (
	"encoding/json/jsontext"

	"prism/internal/auth"
	"prism/internal/service"

	"github.com/google/uuid"
)

type ScriptWriteRequest struct {
	Name    string         `json:"name"`
	Code    *string        `json:"code"`
	Comment jsontext.Value `json:"comment"`
}

type ScriptRollbackRequest struct {
	Version int32          `json:"version"`
	Comment jsontext.Value `json:"comment"`
}

type ScriptMetadata struct {
	ID       uuid.UUID          `json:"id"`
	Name     string             `json:"name"`
	Revision int64              `json:"revision"`
	Actions  auth.ObjectActions `json:"actions"`
}

type ScriptUsage struct {
	ReportID   uuid.UUID `json:"report_id"`
	ReportName string    `json:"report_name"`
	Archived   bool      `json:"archived"`
}

type ScriptListItem struct {
	ScriptMetadata

	Usage []ScriptUsage `json:"usage"`
}

type ScriptWithCode struct {
	ScriptMetadata

	Code    string  `json:"code"`
	Comment *string `json:"comment"`
}

type ScriptDetail struct {
	ScriptListItem

	Code    string  `json:"code"`
	Comment *string `json:"comment"`
}

type ScriptVersionMetadata struct {
	ReportVersionMetadata

	RollbackFrom *int32 `json:"rollback_from"`
}

type ScriptVersion struct {
	ScriptVersionMetadata

	Code string `json:"code"`
}

func ScriptMetadataFrom(item service.Script) ScriptMetadata {
	return ScriptMetadata{
		ID:       item.ID,
		Name:     item.Name,
		Revision: item.Revision,
		Actions:  item.Actions,
	}
}

func ScriptListItemFrom(item service.Script) ScriptListItem {
	usages := make([]ScriptUsage, 0, len(item.Usage))
	for _, row := range item.Usage {
		usages = append(usages, ScriptUsage{
			ReportID:   row.ReportID,
			ReportName: row.ReportName,
			Archived:   row.Archived,
		})
	}

	return ScriptListItem{
		ScriptMetadata: ScriptMetadataFrom(item),
		Usage:          usages,
	}
}
