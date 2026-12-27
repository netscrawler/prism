package dto

import (
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type ReportListViewer struct {
	Actions       auth.ObjectActions `json:"actions"`
	GroupNames    []string           `json:"group_names"`
	GroupsPartial bool               `json:"groups_partial"`
	Active        bool               `json:"active"`
	ID            uuid.UUID          `json:"id"`
	Name          string             `json:"name"`
	Title         string             `json:"title"`
	UsesPeriod    bool               `json:"uses_period"`
}

type ReportListFull struct {
	Actions       auth.ObjectActions `json:"actions"`
	GroupNames    []string           `json:"group_names"`
	GroupsPartial bool               `json:"groups_partial"`
	ID            uuid.UUID          `json:"id"`
	Name          string             `json:"name"`
	Title         string             `json:"title"`
	Active        bool               `json:"active"`
	Archived      bool               `json:"archived"`
	All           bool               `json:"all"`
	Groups        []uuid.UUID        `json:"groups"`
	UpdatedAt     time.Time          `json:"updated_at"`
	LastRunStatus *string            `json:"last_run_status"`
}

func ReportListFullFrom(row sqlcgen.ListReportsRow) ReportListFull {
	result := ReportListFull{
		Actions: auth.NewObjectActions(
			row.Mask,
			row.IsManager,
		),
		GroupNames:    row.GroupNames,
		GroupsPartial: row.GroupsPartial,
		ID:            uuid.UUID(row.ID.Bytes),
		Name:          row.Name,
		Title:         row.Title,
		Active:        row.Active,
		Archived:      row.Archived,
		All:           row.AllAccess,
		Groups:        reportGroupIDs(row.Groups),
		UpdatedAt:     row.UpdatedAt.Time,
	}
	if row.LastRunStatus != "" {
		result.LastRunStatus = &row.LastRunStatus
	}

	return result
}

type ReportFull struct {
	Actions       auth.ObjectActions     `json:"actions"`
	GroupNames    []string               `json:"group_names"`
	GroupsPartial bool                   `json:"groups_partial"`
	Active        bool                   `json:"active"`
	ID            uuid.UUID              `json:"id"`
	DSL           json.RawMessage        `json:"dsl"`
	Version       int                    `json:"version"`
	Revision      int64                  `json:"revision"`
	UpdatedAt     time.Time              `json:"updated_at"`
	UpdatedBy     UpdateActor            `json:"updated_by"`
	Archived      bool                   `json:"archived"`
	Access        ReportAccess           `json:"access"`
	Scheduler     models.SchedulerStatus `json:"scheduler"`
}

type ReportAccess struct {
	All    bool        `json:"all"`
	Groups []uuid.UUID `json:"groups"`
}

func ReportFullFrom(row sqlcgen.GetReportRow) ReportFull {
	return ReportFull{
		Actions: auth.NewObjectActions(
			row.Mask,
			row.IsManager,
		),
		GroupNames:    row.GroupNames,
		GroupsPartial: row.GroupsPartial,
		Active:        row.Active,
		ID:            uuid.UUID(row.ID.Bytes),
		DSL:           row.Dsl,
		Version:       int(row.Version),
		Revision:      row.Revision,
		UpdatedAt:     row.UpdatedAt.Time,
		UpdatedBy:     UpdateActorFrom(row.UpdatedByID, row.UpdatedByLogin),
		Archived:      row.Archived,
		Scheduler: models.SchedulerStatus{
			DesiredRevision: row.DesiredRevision,
			AppliedRevision: row.AppliedRevision,
			State:           row.SchedulerState,
		},
		Access: ReportAccess{
			All:    row.AllAccess,
			Groups: reportGroupIDs(row.Groups),
		},
	}
}

func reportGroupIDs(groups []pgtype.UUID) []uuid.UUID {
	result := make([]uuid.UUID, 0, len(groups))
	for _, group := range groups {
		result = append(result, uuid.UUID(group.Bytes))
	}

	return result
}

type ReportViewer struct {
	Actions         auth.ObjectActions      `json:"actions"`
	GroupNames      []string                `json:"group_names"`
	GroupsPartial   bool                    `json:"groups_partial"`
	Active          bool                    `json:"active"`
	ID              uuid.UUID               `json:"id"`
	Name            string                  `json:"name"`
	Title           string                  `json:"title"`
	Revision        int64                   `json:"revision"`
	UsesPeriod      bool                    `json:"uses_period"`
	DefaultPeriod   *string                 `json:"default_period"`
	PeriodPresets   []models.PeriodName     `json:"period_presets"`
	LiveEnabled     bool                    `json:"live_enabled"`
	CacheTTLMinutes int                     `json:"cache_ttl_minutes,omitempty"`
	Parameters      []ReportParameterViewer `json:"parameters"`
	Outputs         []ReportOutputViewer    `json:"outputs"`
}

type ReportParameterViewer struct {
	Name        string            `json:"name"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Type        params.Type       `json:"type"`
	Required    bool              `json:"required"`
	HasOptions  bool              `json:"has_options"`
	Default     json.RawMessage   `json:"default,omitempty"`
	Enum        []json.RawMessage `json:"enum,omitempty"`
	Minimum     json.RawMessage   `json:"minimum,omitempty"`
	Maximum     json.RawMessage   `json:"maximum,omitempty"`
}

type ReportOutputViewer struct {
	NodeID    string          `json:"node_id"`
	Title     string          `json:"title"`
	Formats   []layout.Format `json:"formats"`
	Dashboard bool            `json:"dashboard"`
}

func ReportViewerFrom(row sqlcgen.GetReportRow) (ReportViewer, error) {
	report, err := dsl.Parse(row.Dsl)
	if err != nil {
		return ReportViewer{}, fmt.Errorf("decode report dsl: %w", err)
	}

	result := ReportViewer{
		Actions: auth.NewObjectActions(
			row.Mask,
			row.IsManager,
		),
		GroupNames:    row.GroupNames,
		GroupsPartial: row.GroupsPartial,
		Active:        row.Active,
		ID:            uuid.UUID(row.ID.Bytes),
		Name:          row.Name,
		Title:         report.Title,
		Revision:      row.Revision,
		UsesPeriod:    report.UsesPeriod,
		PeriodPresets: []models.PeriodName{},
		LiveEnabled:   report.Live.Enabled,
		Parameters:    make([]ReportParameterViewer, 0, len(report.Parameters)),
		Outputs:       []ReportOutputViewer{},
	}
	if report.UsesPeriod {
		result.DefaultPeriod = &report.DefaultPeriod
		result.PeriodPresets = models.PeriodPresets()
	}

	if report.Live.Enabled {
		result.CacheTTLMinutes = report.Live.CacheTTLMinutes
	}

	for _, decl := range report.Parameters {
		result.Parameters = append(result.Parameters, ReportParameterViewer{
			Name: decl.Name, Title: decl.Title, Description: decl.Description,
			Type: decl.Type, Required: decl.Required, Default: decl.Default,
			HasOptions: decl.OptionsFrom != nil,
			Enum:       decl.Enum, Minimum: decl.Minimum, Maximum: decl.Maximum,
		})
	}

	for _, node := range report.Nodes {
		if node.Component != "snk.report" {
			continue
		}

		props := struct {
			Title   string          `json:"title"`
			Formats []layout.Format `json:"formats"`
		}{Formats: []layout.Format{}}
		if decodeErr := json.Unmarshal(
			node.Properties,
			&props,
		); decodeErr != nil {
			return ReportViewer{}, fmt.Errorf(
				"decode report output: %w",
				decodeErr,
			)
		}

		result.Outputs = append(result.Outputs, ReportOutputViewer{
			NodeID:    node.ID,
			Title:     cmp.Or(props.Title, report.Title),
			Formats:   props.Formats,
			Dashboard: slices.Contains(props.Formats, layout.FormatHTML),
		})
	}

	return result, nil
}

type ReportCopyRequest struct {
	Replacements map[string]string `json:"connection_replacements"`
	Name         *string           `json:"name"`
	Comment      jsontext.Value    `json:"comment"`
}

type ReportDeleteRequest struct {
	Confirm bool `json:"confirm"`
}

type ReportVersionMetadata struct {
	Version   int32       `json:"version"`
	Author    UpdateActor `json:"author"`
	CreatedAt string      `json:"created_at"`
	Comment   *string     `json:"comment"`
}

func VersionMetadata(
	version int32,
	authorID pgtype.UUID,
	authorLogin string,
	createdAt pgtype.Timestamptz,
	comment *string,
) ReportVersionMetadata {
	return ReportVersionMetadata{
		Version:   version,
		Author:    UpdateActorFrom(authorID, authorLogin),
		CreatedAt: createdAt.Time.UTC().Format(TimeLayout),
		Comment:   comment,
	}
}

type ReportVersion struct {
	ReportVersionMetadata

	DSL json.RawMessage `json:"dsl"`
}

type ReportRollbackRequest struct {
	Version int32          `json:"version"`
	Comment jsontext.Value `json:"comment"`
}

type ReportWriteRequest struct {
	DSL     jsontext.Value `json:"dsl"`
	Comment jsontext.Value `json:"comment"`
}
