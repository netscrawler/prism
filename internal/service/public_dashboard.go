package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/export/layout"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"

	"github.com/jackc/pgx/v5"
)

// ErrNoDashboardVersion означает, что для публичной ссылки нет сохранённого HTML по умолчанию.
var ErrNoDashboardVersion = errors.New("no default dashboard version")

// PublicReport содержит результат генерации или сохранённый HTML.
// Вызывающий закрывает Dashboard, если файл открыт.
type PublicReport struct {
	models.Data

	Dashboard    *os.File
	ScriptHashes []string
}

func firstDashboardNode(raw []byte) (string, error) {
	report, err := dsl.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("read public report DSL: %w", err)
	}

	for _, node := range report.Nodes {
		if slices.Contains(
			dsl.ReportFormats([]dsl.Node{node}),
			layout.FormatHTML,
		) {
			return node.ID, nil
		}
	}

	return "", nil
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
		}, nil
	}

	defer file.Close()

	if err != nil {
		return PublicReport{}, err
	}

	return PublicReport{}, runqueue.ErrPublicReportChanged
}
