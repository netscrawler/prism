package document

import (
	"context"

	"prism/internal/export/layout"
	"prism/internal/export/table"
)

// PreviewBlock связывает результат с блоком даже при изменении его места в сетке.
type PreviewBlock struct {
	ID     string             `json:"id"`
	Status string             `json:"status"`
	Error  *layout.FieldError `json:"error,omitempty"`
}

type previewState struct {
	issues map[string]*layout.FieldError
	blocks []PreviewBlock
}

func (p *previewState) record(id string, issue *layout.FieldError) {
	status := "ok"
	if issue != nil {
		status = "error"
	}

	p.blocks = append(
		p.blocks,
		PreviewBlock{ID: id, Status: status, Error: issue},
	)
}

// ResolvePreview пропускает ошибочные блоки только при правке на сохранённой выборке.
func ResolvePreview(
	ctx context.Context,
	tables map[string]table.Table,
	l layout.Layout,
	page PageContext,
	issues map[string]*layout.FieldError,
) (*Doc, []PreviewBlock, error) {
	preview := previewState{issues: issues}
	doc, err := resolve(ctx, tables, l, page, false, allClicks, &preview)

	return doc, preview.blocks, err
}
