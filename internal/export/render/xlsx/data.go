package xlsx

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/cases"
)

const (
	dataSheet         = "Данные"
	tableHeaderLength = 255
)

func usedTables(definition layout.Layout) []string {
	var names []string

	seen := make(map[string]bool)
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}

	walk := func(rows []layout.Row) {
		for _, row := range rows {
			for _, block := range row.Blocks {
				switch block.Type {
				case layout.BlockTypeTable, layout.BlockTypeChart:
					add(block.Table)
				case layout.BlockTypeMetric:
					add(block.Table)

					if block.Spark != nil {
						add(block.Spark.Table)
					}

				default:
				}
			}
		}
	}

	if len(definition.Tabs) == 0 {
		walk(definition.Rows)
	} else {
		for _, tab := range definition.Tabs {
			walk(tab.Rows)
		}
	}

	return names
}

func writeDataSheets(
	ctx context.Context,
	book *excelize.File,
	definition layout.Layout,
	tables map[string]table.Table,
	loc *time.Location,
	charts map[string][]*nativeChart,
) error {
	styles := make(map[string]int)
	for _, name := range usedTables(definition) {
		if err := ctx.Err(); err != nil {
			return err
		}

		source, found := tables[name]
		if !found {
			return errors.New("xlsx source table is unavailable")
		}

		sheet := uniqueSheetName(name, dataSheet, book.GetSheetList())
		if _, err := book.NewSheet(sheet); err != nil {
			return fmt.Errorf("add xlsx data sheet: %w", err)
		}

		if err := writeDataSheet(
			ctx,
			book,
			sheet,
			source,
			styles,
			loc,
			charts[name],
		); err != nil {
			return fmt.Errorf("write xlsx data sheet: %w", err)
		}
	}

	return nil
}

func writeDataSheet(
	ctx context.Context,
	book *excelize.File,
	sheet string,
	source table.Table,
	styles map[string]int,
	loc *time.Location,
	charts []*nativeChart,
) error {
	if len(source.Columns) == 0 || len(source.Columns) > excelize.MaxColumns {
		return excelize.ErrColumnNumber
	}

	if len(source.Rows) >= excelize.TotalRows {
		return excelize.ErrMaxRows
	}

	stream, err := book.NewStreamWriter(sheet)
	if err != nil {
		return err
	}

	projection, err := prepareChartColumns(sheet, len(source.Columns), charts)
	if err != nil {
		return err
	}

	headers := dataHeaders(source.Columns)
	if len(projection.columns) > 0 {
		if hiddenErr := projection.hideTechnicalColumns(
			stream,
			len(source.Columns),
		); hiddenErr != nil {
			return hiddenErr
		}

		headers = append(headers, projection.headers()...)
	}

	if headerErr := stream.SetRow(
		"A1",
		headers,
	); headerErr != nil {
		return headerErr
	}

	columnStyles, err := dataColumnStyles(book, source.Columns, styles)
	if err != nil {
		return err
	}

	if rowsErr := writeDataRows(
		ctx,
		stream,
		source.Rows,
		columnStyles,
		loc,
		projection,
	); rowsErr != nil {
		return rowsErr
	}

	end, err := excelize.CoordinatesToCellName(
		len(source.Columns),
		max(2, len(source.Rows)+1),
	)
	if err != nil {
		return err
	}

	if err := stream.AddTable(&excelize.Table{Range: "A1:" + end}); err != nil {
		return err
	}

	return stream.Flush()
}

func dataHeaders(columns []table.Column) []any {
	headers := make([]any, len(columns))
	used := make(map[string]bool, len(columns))
	fold := cases.Fold()

	for i, column := range columns {
		base := column.Name
		if strings.TrimSpace(base) == "" {
			base = "Column" + strconv.Itoa(i+1)
		}

		name := trimUTF16(base, tableHeaderLength)
		for j := 2; used[fold.String(name)]; j++ {
			suffix := "_" + strconv.Itoa(j)

			name = trimUTF16(base, tableHeaderLength-len(suffix)) + suffix
		}

		used[fold.String(name)] = true
		headers[i] = name
	}

	return headers
}

func dataColumnStyles(
	book *excelize.File,
	columns []table.Column,
	styles map[string]int,
) ([]int, error) {
	ids := make([]int, len(columns))
	for i, column := range columns {
		code := format.ExcelNumFmt(format.Spec{}.WithDefault(column.Type))
		if code == "@" {
			continue
		}

		id, found := styles[code]
		if !found {
			var err error

			id, err = book.NewStyle(&excelize.Style{CustomNumFmt: &code})
			if err != nil {
				return nil, err
			}

			styles[code] = id
		}

		ids[i] = id
	}

	return ids, nil
}

func writeDataRows(
	ctx context.Context,
	stream *excelize.StreamWriter,
	rows [][]any,
	styles []int,
	loc *time.Location,
	projection chartColumns,
) error {
	cells := make([]any, len(styles), len(styles)+len(projection.columns))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}

		if len(row) != len(cells) {
			return errors.New("xlsx source row does not match the column count")
		}

		for j, raw := range row {
			value := dataCellValue(raw, loc)
			if err := validateCellText(value); err != nil {
				return err
			}

			cells[j] = value
			if value != nil && styles[j] != 0 {
				cells[j] = excelize.Cell{StyleID: styles[j], Value: value}
			}
		}

		values := cells
		if i < projection.rows {
			values = projection.appendRow(cells, i, loc)
		}

		if err := stream.SetRow("A"+strconv.Itoa(i+2), values); err != nil {
			return err
		}
	}

	return nil
}

func dataCellValue(value any, loc *time.Location) any {
	switch raw := value.(type) {
	case time.Duration:
		return float64(raw) / float64(24*time.Hour)
	case time.Time:
		local := raw.In(loc)
		if local.Year() < 1900 || local.Year() > 9999 {
			return raw.UTC().Format(time.RFC3339Nano)
		}

		return local

	default:
		return value
	}
}

// DataSheet задаёт имя и данные отдельного листа книги.
type DataSheet struct {
	Name string
	Data *table.Table
}

// RenderData записывает только выбранные таблицы в порядке их передачи.
func RenderData(
	ctx context.Context,
	sheets []DataSheet,
	loc *time.Location,
) (data []byte, err error) {
	book := excelize.NewFile()
	defer func() { err = errors.Join(err, book.Close()) }()

	loc = format.ReportLocation(loc)

	styles := make(map[string]int)

	for i, source := range sheets {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		sheet, sheetErr := addSheet(book, source.Name, dataSheet, i)
		if sheetErr != nil {
			return nil, sheetErr
		}

		if writeErr := writeDataSheet(
			ctx,
			book,
			sheet,
			*source.Data,
			styles,
			loc,
			nil,
		); writeErr != nil {
			return nil, writeErr
		}
	}

	output, err := book.WriteToBuffer()
	if err != nil {
		return nil, err
	}

	return output.Bytes(), nil
}
