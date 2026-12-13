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
	if reportErr := writeReportSheets(ctx, book, doc, loc); reportErr != nil {
		return nil, reportErr
	}

	if dataErr := writeDataSheets(
		ctx,
		book,
		definition,
		tables,
		loc,
	); dataErr != nil {
		return nil, dataErr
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
