package xlsx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/xuri/excelize/v2"
)

// Render записывает разрешённый документ и использованные входные таблицы в XLSX.
func Render(
	ctx context.Context,
	doc *document.Doc,
	definition layout.Layout,
	tables map[string]table.Table,
	location *time.Location,
) ([]byte, error) {
	return RenderWithCharts(ctx, doc, definition, tables, location, nil)
}

// RenderWithCharts добавляет снимки ненативных графиков в XLSX.
func RenderWithCharts(
	ctx context.Context,
	doc *document.Doc,
	definition layout.Layout,
	tables map[string]table.Table,
	location *time.Location,
	chartImages map[string][]byte,
) (data []byte, err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}

	if doc == nil {
		return nil, errors.New("xlsx render requires a resolved document")
	}

	book := excelize.NewFile()
	defer func() { err = errors.Join(err, book.Close()) }()

	loc := format.ReportLocation(location)

	charts, err := writeReportSheets(
		ctx,
		book,
		doc,
		loc,
		chartImages,
	)
	if err != nil {
		return nil, err
	}

	if dataErr := writeDataSheets(
		ctx,
		book,
		definition,
		tables,
		loc,
		nativeChartsBySource(definition, charts),
	); dataErr != nil {
		return nil, dataErr
	}

	if chartErr := writeNativeCharts(ctx, book, charts); chartErr != nil {
		return nil, chartErr
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}

	output, err := book.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("write xlsx workbook: %w", err)
	}

	return output.Bytes(), nil
}
