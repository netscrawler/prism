package service

import (
	"cmp"
	"context"
	"encoding/json"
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

// PreviewLayoutResult содержит HTML исправных блоков и состояния всех блоков.
type PreviewLayoutResult struct {
	html.Result

	Blocks []document.PreviewBlock
}

// RenderPreviewLayout строит HTML на выборке автора, не разрешая зависимости запуска повторно.
func RenderPreviewLayout(
	ctx context.Context,
	snapshot []byte,
	file io.Reader,
	title string,
	raw json.RawMessage,
) (PreviewLayoutResult, error) {
	page, err := previewPage(snapshot)
	if err != nil {
		return PreviewLayoutResult{}, err
	}

	tables, err := pipeline.ReadPreviewTables(file)
	if err != nil {
		return PreviewLayoutResult{}, err
	}

	properties, err := json.Marshal(map[string]any{
		"title":   title,
		"formats": []layout.Format{layout.FormatHTML},
		"layout":  raw,
	})
	if err != nil {
		return PreviewLayoutResult{}, err
	}

	report, issues, err := layout.ParsePreview(
		properties,
		slices.Sorted(maps.Keys(tables)),
	)
	if err != nil {
		return PreviewLayoutResult{}, err
	}

	page.Title = cmp.Or(report.Title, page.Title)

	doc, blocks, err := document.ResolvePreview(
		ctx,
		tables,
		report.Layout,
		page,
		issues,
	)
	if err != nil {
		return PreviewLayoutResult{}, err
	}

	result, err := html.Render(doc)

	return PreviewLayoutResult{Result: result, Blocks: blocks}, err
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
