package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"

	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/runqueue"

	"github.com/jackc/pgx/v5"
)

// ErrNoDashboardVersion означает, что для публичной ссылки нет сохранённого HTML по умолчанию.
var ErrNoDashboardVersion = errors.New("no default dashboard version")

// PublicReport содержит результат генерации или сохранённый HTML.
// Вызывающий закрывает Dashboard, если файл открыт.
type PublicReport struct {
	models.Data

	Dashboard *os.File
	Downloads []layout.Format
}

// PublicRequest различает просмотр, его содержимое и прямое скачивание.
type PublicRequest struct {
	Content  bool
	Download layout.Format
}

func publicOutputs(nodes []dsl.Node) []models.PublicOutput {
	var outputs []models.PublicOutput

	for _, node := range nodes {
		for _, format := range dsl.ReportFormats([]dsl.Node{node}) {
			outputs = append(
				outputs,
				models.PublicOutput{NodeID: node.ID, Format: format},
			)
		}
	}

	return outputs
}

// selectPublicOutput не даёт прав на новые выходы, даже если их формат совпадает.
func selectPublicOutput(
	link sqlcgen.PublicLink,
	report *models.Report,
	req PublicRequest,
) ([]layout.Format, error) {
	definition, err := dsl.Parse(report.DSL)
	if err != nil {
		return nil, err
	}

	if params.RequiresRequest(definition.Parameters) {
		return nil, models.ErrNotFound
	}

	var granted []models.PublicOutput

	if err := json.Unmarshal(link.Outputs, &granted); err != nil {
		return nil, err
	}

	if len(granted) == 0 || link.Legacy && req != (PublicRequest{}) {
		return nil, models.ErrNotFound
	}

	current := make(map[models.PublicOutput]bool)
	for _, output := range publicOutputs(definition.Nodes) {
		current[output] = true
	}

	// Для просмотра закреплён узел, для скачивания — пара узла и формата.
	viewNode := granted[0].NodeID
	for _, output := range granted {
		if output.Format == layout.FormatHTML {
			viewNode = output.NodeID

			break
		}
	}

	var (
		formats  []layout.Format
		selected models.PublicOutput
	)

	for _, output := range granted {
		if !current[output] {
			continue
		}

		if link.Legacy {
			report.PublicOutputs = append(report.PublicOutputs, output)

			continue
		}

		if req.Download != "" {
			if req.Download == output.Format {
				report.PublicOutputs = []models.PublicOutput{output}

				return nil, nil
			}

			continue
		}

		formats = append(formats, output.Format)
		if output.NodeID == viewNode &&
			(selected.NodeID == "" || output.Format == layout.FormatHTML) {
			selected = output
		}
	}

	if link.Legacy && len(report.PublicOutputs) > 0 {
		report.PublicLegacy = true

		return nil, nil
	}

	if selected.NodeID == "" {
		return nil, models.ErrNotFound
	}

	if !req.Content {
		return formats, nil
	}

	report.PublicOutputs = []models.PublicOutput{selected}

	return nil, nil
}

func (r *Report) openPublicDashboard(
	ctx context.Context,
	link sqlcgen.PublicLink,
	revision int64,
	nodeID string,
) (PublicReport, error) {
	version, err := sqlcgen.New(r.pool).
		GetLatestDefaultDashboardVersion(ctx, sqlcgen.GetLatestDefaultDashboardVersionParams{
			ReportID: link.ReportID,
			NodeID:   nodeID,
		})
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicReport{}, ErrNoDashboardVersion
	}

	if err != nil {
		return PublicReport{}, fmt.Errorf(
			"read latest dashboard version: %w",
			err,
		)
	}

	file, err := r.artifacts.OpenDashboard(version.HtmlPath, version.SizeBytes)
	if err != nil {
		return PublicReport{}, ErrNoDashboardVersion
	}

	current, err := r.publicReport(ctx, link)
	if err == nil && current.Revision == revision {
		return PublicReport{
			Dashboard:    file,
			ScriptHashes: version.ScriptHashes,
			FileName:     current.Name + ".html",
		}, nil
	}

	defer file.Close()

	if err != nil {
		return PublicReport{}, err
	}

	return PublicReport{}, runqueue.ErrPublicReportChanged
}
