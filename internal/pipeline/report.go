package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"prism/internal/component"
	"prism/internal/export"
	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
)

// Artifact содержит файл и ID узла snk.report, который его сформировал.
type Artifact struct {
	export.Artifact

	ID     uuid.UUID `json:"id"`
	RunID  uuid.UUID `json:"run_id"`
	NodeID string    `json:"node_id"`
}

// DashboardRun содержит период и параметры, использованные для HTML.
type DashboardRun struct {
	Period   *models.ResolvedPeriod
	Params   params.Values
	Defaults bool
}

func dashboardRun(snap Snapshot) *DashboardRun {
	run := &DashboardRun{Params: snap.Params.Values, Defaults: true}
	if snap.DSL.UsesPeriod {
		run.Period = &models.ResolvedPeriod{
			From: snap.Period.From.UTC(),
			To:   snap.Period.To.UTC(),
			TZ: format.ReportLocation(snap.Location).
				String(),
			Preset: snap.Period.Preset,
		}
		run.Defaults = snap.Period.Preset == models.PeriodName(
			snap.DSL.DefaultPeriod,
		)
	}

	for name := range snap.Params.Values {
		if snap.Params.Sources[name] != params.SourceDefault {
			run.Defaults = false

			break
		}
	}

	return run
}

func (r *execution) renderSinks(
	ctx context.Context,
	snap Snapshot,
	result *Result,
) error {
	page := document.PageContext{
		PeriodFrom: r.period.From,
		PeriodTo:   r.period.To,
		Params:     r.params,
		Title:      snap.DSL.Title,
		RunTime:    snap.RunTime,
		Location:   format.ReportLocation(snap.Location),
	}

	for i, node := range r.nodes {
		if err := ctx.Err(); err != nil {
			return err
		}

		if node.kind != component.Sink || node.result.Status == Pruned {
			continue
		}

		if result.Skipped ||
			(snap.PublicFormats != nil && len(snap.PublicFormats[node.node.ID]) == 0) ||
			(snap.ViewNode != "" && node.node.ID != snap.ViewNode) {
			node.result.Status = Skipped
			node.telemetry.State = string(Skipped)

			continue
		}

		page.NodeIndex = i

		started := time.Now()
		failures := len(result.OutputErrors)
		r.renderReport(
			r.nodeContext(ctx, node.node.ID),
			node,
			snap,
			page,
			result,
		)

		nodeErr := ctx.Err()
		if nodeErr == nil && len(result.OutputErrors) > failures {
			nodeErr = result.OutputErrors[failures]
		}

		node.finishTelemetry(ctx, started, nodeErr)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if len(result.Artifacts) == 0 {
		return result.OutputError()
	}

	if !r.preview && !snap.Draft && snap.ViewNode == "" &&
		snap.PublicFormats == nil &&
		slices.ContainsFunc(result.Artifacts, func(file Artifact) bool {
			return file.HTML != nil
		}) {
		result.Dashboard = dashboardRun(snap)
	}

	return nil
}

// OutputError объединяет безопасные ошибки выходов в порядке их исполнения.
func (r *Result) OutputError() error {
	failures := make([]error, len(r.OutputErrors))
	for i, failure := range r.OutputErrors {
		failures[i] = failure
	}

	return errors.Join(failures...)
}

func (r *execution) renderReport(
	ctx context.Context,
	node graphNode,
	snap Snapshot,
	page document.PageContext,
	result *Result,
) {
	var props layout.Report

	if err := json.Unmarshal(node.node.Properties, &props); err != nil {
		node.result.Status = Failed
		result.OutputErrors = append(result.OutputErrors, &NodeError{
			NodeID:  node.node.ID,
			Code:    document.RenderFailed,
			Path:    fmt.Sprintf("/nodes/%d/properties", page.NodeIndex),
			Message: "Некорректные свойства выхода отчёта.",
			cause:   err,
		})

		return
	}

	tables := make(map[string]table.Table, len(node.result.Inputs))
	for name, data := range node.result.Inputs {
		view := *data
		if r.preview {
			if params.IsSQLTableName(name) {
				continue
			}

			view.Rows = previewRows(data.Rows, previewRowLimit)
		}

		tables[name] = view
	}

	reportName := snap.DSL.Name
	if r.preview {
		reportName = cmp.Or(reportName, "preview")
	}

	switch {
	case snap.PublicFormats != nil:
		props.Formats = snap.PublicFormats[node.node.ID]
	case r.preview || snap.ViewNode != "":
		props.Formats = []layout.Format{layout.FormatHTML}
	case snap.Draft && !slices.Contains(props.Formats, layout.FormatHTML):
		props.Formats = append(props.Formats, layout.FormatHTML)
	}

	page.Title = cmp.Or(props.Title, page.Title)
	page.Preview = r.preview

	output := export.Render(ctx, export.Input{
		Tables:      tables,
		Layout:      props.Layout,
		Formats:     props.Formats,
		PageContext: page,
		FileName:    props.FileName,
		ReportName:  reportName,
		Browser:     r.runner.config.Browser,
	})

	for _, artifact := range output.Artifacts {
		result.Artifacts = append(
			result.Artifacts,
			Artifact{
				ID:       uuid.New(),
				RunID:    result.RunID,
				NodeID:   node.node.ID,
				Artifact: artifact,
			},
		)
		node.telemetry.Artifacts = append(
			node.telemetry.Artifacts,
			models.RunNodeArtifact{
				Name: artifact.Name,
				Size: len(artifact.Bytes),
			},
		)
	}

	if len(output.Artifacts) == 0 && len(output.Errors) == 0 {
		node.result.Status = Failed
		result.OutputErrors = append(result.OutputErrors, &NodeError{
			NodeID: node.node.ID,
			Code:   document.RenderFailed,
			Path: fmt.Sprintf(
				"/nodes/%d/properties/formats",
				page.NodeIndex,
			),
			Message: "Выход отчёта не сформировал артефактов.",
		})

		return
	}

	node.result.Status = Succeeded
	for i, kind := range props.Formats {
		if err := output.Errors[kind]; err != nil {
			node.result.Status = Failed

			path := fmt.Sprintf(
				"/nodes/%d/properties/formats/%d",
				page.NodeIndex,
				i,
			)

			result.OutputErrors = append(
				result.OutputErrors,
				renderError(node.node.ID, kind, path, err),
			)
		}
	}
}

func renderError(
	nodeID string,
	kind layout.Format,
	path string,
	err error,
) *NodeError {
	failure := &NodeError{
		NodeID:  nodeID,
		Code:    document.RenderFailed,
		Format:  kind,
		Path:    path,
		Message: "Не удалось сформировать артефакт.",
		cause:   err,
	}

	if block, ok := errors.AsType[document.BlockError](err); ok {
		failure.Code = block.Code
		failure.Path = cmp.Or(block.Path, path)
		failure.Message = block.Message
	}

	return failure
}
