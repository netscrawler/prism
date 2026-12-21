package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/render/html"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/runqueue"
)

// RenderPreviewLayout строит HTML на выборке автора, не разрешая зависимости запуска повторно.
func RenderPreviewLayout(
	ctx context.Context,
	snapshot []byte,
	file io.Reader,
	title string,
	raw json.RawMessage,
) (html.Result, error) {
	page, err := previewPage(snapshot)
	if err != nil {
		return html.Result{}, err
	}

	tables, err := pipeline.ReadPreviewTables(file)
	if err != nil {
		return html.Result{}, err
	}

	properties, err := json.Marshal(map[string]any{
		"title":   title,
		"formats": []layout.Format{layout.FormatHTML},
		"layout":  raw,
	})
	if err != nil {
		return html.Result{}, err
	}

	report, issues := layout.ParseReport(
		properties,
		slices.Sorted(maps.Keys(tables)),
	)
	if len(issues) > 0 {
		return html.Result{}, errors.New("invalid preview layout")
	}

	page.Title = cmp.Or(report.Title, page.Title)

	doc, err := document.ResolveDashboard(ctx, tables, report.Layout, page)
	if err != nil {
		return html.Result{}, err
	}

	return html.Render(doc)
}

func previewPage(snapshot []byte) (document.PageContext, error) {
	var snap runqueue.Snapshot

	if err := json.Unmarshal(snapshot, &snap); err != nil {
		return document.PageContext{}, err
	}

	definition, err := dsl.Parse(snap.DSL)
	if err != nil {
		return document.PageContext{}, err
	}

	index := slices.IndexFunc(
		definition.Nodes,
		func(n dsl.Node) bool { return n.ID == snap.PreviewNode && n.Component == "snk.report" },
	)
	if index < 0 {
		return document.PageContext{}, models.ErrNotFound
	}

	location, err := time.LoadLocation(snap.Timezone)
	if err != nil {
		return document.PageContext{}, err
	}

	values, err := params.Restore(definition.Parameters, snap.Params)
	if err != nil {
		return document.PageContext{}, err
	}

	page := document.PageContext{
		NodeIndex: index,
		Title:     definition.Title,
		RunTime:   snap.RunTime.In(location),
		Location:  location,
		Params:    values.Values,
	}
	if snap.Period != nil {
		page.PeriodFrom = snap.Period.From
		page.PeriodTo = snap.Period.To
		page.Params["period_from"] = page.PeriodFrom
		page.Params["period_to"] = page.PeriodTo
	}

	return page, nil
}
