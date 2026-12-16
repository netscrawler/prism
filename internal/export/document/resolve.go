package document

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
)

const (
	// RenderFailed — код ошибки разрешения блока.
	RenderFailed = "render_failed"
	// ChartTooLarge — код превышения ограничений размера графика.
	ChartTooLarge = "chart_too_large"
)

// BlockError содержит безопасное описание и путь JSON Pointer из узла.
type BlockError struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Error возвращает путь и описание ошибки.
func (err BlockError) Error() string {
	return err.Path + ": " + err.Message
}

// Resolve строит документ и прерывает работу при первой ошибке блока.
func Resolve(
	ctx context.Context,
	tables map[string]table.Table,
	l layout.Layout,
	pageCtx PageContext,
) (*Doc, error) {
	return resolve(ctx, tables, l, pageCtx, false, false)
}

// ResolveDashboard строит HTML-документ и его серверную карту кликов.
func ResolveDashboard(
	ctx context.Context,
	tables map[string]table.Table,
	l layout.Layout,
	pageCtx PageContext,
) (*Doc, error) {
	return resolve(ctx, tables, l, pageCtx, false, true)
}

// ResolveTables разрешает табличные блоки для CSV с исходными путями ошибок.
func ResolveTables(
	ctx context.Context,
	tables map[string]table.Table,
	l layout.Layout,
	pageCtx PageContext,
) (*Doc, error) {
	return resolve(ctx, tables, l, pageCtx, true, false)
}

func resolve(
	ctx context.Context,
	tables map[string]table.Table,
	l layout.Layout,
	pageCtx PageContext,
	onlyTables bool,
	clicks bool,
) (*Doc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	page := l.Page
	if page.Title == "" {
		page.Title = pageCtx.Title
	}

	path := fmt.Sprintf("/nodes/%d/properties/layout", pageCtx.NodeIndex)
	resolver := resolver{tables: tables, pageCtx: pageCtx, clicks: clicks}

	if !onlyTables {
		var err error

		page, err = resolver.resolvePage(ctx, page, path+"/page")
		if err != nil {
			return nil, err
		}
	}

	if len(l.Tabs) == 0 {
		rows, err := resolver.resolveRows(
			ctx,
			l.Rows,
			path+"/rows",
			onlyTables,
		)
		if err != nil {
			return nil, err
		}

		return &Doc{
			Page:     page,
			Tabs:     []Tab{{Rows: rows}},
			clickErr: resolver.clickErr,
		}, nil
	}

	tabs := make([]Tab, len(l.Tabs))
	for i, tab := range l.Tabs {
		rows, err := resolver.resolveRows(
			ctx,
			tab.Rows,
			fmt.Sprintf("%s/tabs/%d/rows", path, i),
			onlyTables,
		)
		if err != nil {
			return nil, err
		}

		tabs[i] = Tab{ID: tab.ID, Title: tab.Title, Rows: rows}
	}

	return &Doc{Page: page, Tabs: tabs, clickErr: resolver.clickErr}, nil
}

func (r *resolver) resolvePage(
	ctx context.Context,
	page layout.Page,
	path string,
) (layout.Page, error) {
	header, err := r.interpolate(ctx, page.Header, nil)
	if err != nil {
		return layout.Page{}, withBlockPath(err, path+"/header")
	}

	footer, err := r.interpolate(ctx, page.Footer, nil)
	if err != nil {
		return layout.Page{}, withBlockPath(err, path+"/footer")
	}

	page.Header = header
	page.Footer = footer

	return page, nil
}

func (r *resolver) resolveRows(
	ctx context.Context,
	rows []layout.Row,
	path string,
	onlyTables bool,
) ([]Row, error) {
	resolved := make([]Row, len(rows))
	for rowIndex, row := range rows {
		blocks := make([]Block, len(row.Blocks))
		for blockIndex, block := range row.Blocks {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			if onlyTables && block.Type != layout.BlockTypeTable {
				continue
			}

			blockPath := fmt.Sprintf(
				"%s/%d/blocks/%d",
				path,
				rowIndex,
				blockIndex,
			)

			view, err := r.resolveBlock(ctx, block, blockPath)
			if err != nil {
				return nil, withBlockPath(err, blockPath)
			}

			blocks[blockIndex] = view
		}

		resolved[rowIndex] = Row{Blocks: blocks}
	}

	return resolved, nil
}

func (r *resolver) resolveBlock(
	ctx context.Context,
	block layout.Block,
	path string,
) (Block, error) {
	view := Block{
		ID:     block.ID,
		Type:   block.Type,
		Width:  block.Width,
		Title:  block.Title,
		Source: block.Table,
	}
	switch block.Type {
	case layout.BlockTypeHeading:
		content, err := r.interpolate(ctx, block.Text, nil)
		if err != nil {
			return Block{}, err
		}

		view.Heading = &HeadingView{Text: content}

	case layout.BlockTypeText:
		content, err := r.interpolateMarkdown(ctx, block.Text)
		if err != nil {
			return Block{}, err
		}

		view.Text = content

	case layout.BlockTypeDivider:
		view.Divider = &Divider{}
	case layout.BlockTypeTable, layout.BlockTypeChart, layout.BlockTypeMetric:
		source, ok := r.tables[block.Table]
		if !ok {
			return Block{}, blockFailure("Входная таблица недоступна.")
		}

		var err error

		loc := r.pageCtx.Location
		shown := source.Rows

		switch block.Type {
		case layout.BlockTypeTable:
			view.Table, shown, err = resolveTable(
				ctx,
				source,
				block.TableOptions,
				loc,
			)

		case layout.BlockTypeMetric:
			view.Metric, err = resolveMetric(ctx, r.tables, source, block, loc)
		default:
			view.Chart, err = resolveChart(ctx, source, block, loc)
		}

		if err != nil {
			return Block{}, err
		}

		if r.clicks && r.clickErr == nil && block.OnClick != nil &&
			block.Type != layout.BlockTypeMetric {
			view.Click, err = resolveClickBlock(
				ctx,
				*block.OnClick,
				source.Columns,
				shown,
				loc,
				visibleChartRows(view.Chart, len(shown)),
			)
			switch {
			case err != nil:
				r.clickErr = withBlockPath(err, path+"/on_click")
			case view.Table != nil:
				view.Table.Clickable = true
			default:
				view.Chart.Clickable = true
			}
		}

	default:
		return Block{}, blockFailure("Неизвестный вид блока.")
	}

	return view, nil
}

func withBlockPath(err error, path string) error {
	if failure, ok := errors.AsType[BlockError](err); ok {
		failure.Path = path

		return failure
	}

	return err
}

func blockFailure(message string) BlockError {
	return BlockError{Code: RenderFailed, Message: message}
}
