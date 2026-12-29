// Package csv формирует CSV-файлы для табличных блоков отчёта.
package csv

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

// File содержит имя и данные одного табличного блока.
type File struct {
	Name  string
	Bytes []byte
}

// Render формирует файлы в порядке блоков документа.
func Render(
	ctx context.Context,
	doc *document.Doc,
	name string,
) ([]File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	type tableFile struct {
		base string
		view *document.TableView
	}

	var tables []tableFile

	names := make(map[string]int)

	for _, tab := range doc.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				if block.Table != nil {
					base := layout.CleanFileName(block.Source, "table")

					tables = append(tables, tableFile{base, block.Table})
					names[base] = 0
				}
			}
		}
	}

	files := make([]File, 0, len(tables))
	for _, table := range tables {
		data, err := renderTable(ctx, table.view)
		if err != nil {
			return nil, err
		}

		fileName := name + "_" + uniqueName(table.base, names) + ".csv"

		files = append(files, File{Name: fileName, Bytes: data})
	}

	return files, nil
}

func uniqueName(base string, names map[string]int) string {
	if names[base] == 0 {
		names[base] = 1

		return base
	}

	for {
		names[base]++

		name := base + "_" + strconv.Itoa(names[base])
		if _, exists := names[name]; !exists {
			names[name] = 1

			return name
		}
	}
}

func renderTable(
	ctx context.Context,
	view *document.TableView,
) ([]byte, error) {
	record := make([]string, len(view.Columns))
	for i, column := range view.Columns {
		record[i] = column.Title
	}

	return writeRows(
		ctx,
		record,
		view.AllCells,
		func(cell document.Cell) string {
			return cell.Text
		},
	)
}

// RenderData выгружает исходные значения без округления по формату отчёта.
func RenderData(
	ctx context.Context,
	source *table.Table,
	loc *time.Location,
) ([]byte, error) {
	loc = format.ReportLocation(loc)

	record := make([]string, len(source.Columns))

	for i, column := range source.Columns {
		record[i] = safeText(column.Name)
	}

	return writeRows(ctx, record, source.Rows, func(value any) string {
		switch raw := value.(type) {
		case nil:
			return ""
		case string:
			return safeText(raw)
		case time.Time:
			return raw.In(loc).Format(time.RFC3339Nano)
		default:
			return fmt.Sprint(raw)
		}
	})
}

func safeText(value string) string {
	text := strings.TrimSpace(value)
	if text != "" && strings.IndexByte("=+-@", text[0]) >= 0 {
		return "'" + value
	}

	return value
}

func writeRows[T any](
	ctx context.Context,
	record []string,
	rows [][]T,
	text func(T) string,
) ([]byte, error) {
	var data bytes.Buffer

	data.WriteString("\uFEFF")

	writer := csv.NewWriter(&data)

	writer.Comma = ';'

	if err := writer.Write(record); err != nil {
		return nil, err
	}

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if len(row) != len(record) {
			return nil, errors.New(
				"csv source row does not match the column count",
			)
		}

		for i, value := range row {
			record[i] = text(value)
		}

		if len(record) == 1 && record[0] == "" {
			// encoding/csv читает пустую строку только с кавычками.
			writer.Flush()
			data.WriteString("\"\"\n")

			continue
		}

		if err := writer.Write(record); err != nil {
			return nil, err
		}
	}

	writer.Flush()

	return data.Bytes(), writer.Error()
}
