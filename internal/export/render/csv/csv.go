// Package csv формирует CSV-файлы для табличных блоков отчёта.
package csv

import (
	"bytes"
	"context"
	"encoding/csv"
	"strconv"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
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
	table *document.TableView,
) ([]byte, error) {
	var data bytes.Buffer

	data.WriteString("\uFEFF")

	writer := csv.NewWriter(&data)

	writer.Comma = ';'

	record := make([]string, len(table.Columns))
	for i, column := range table.Columns {
		record[i] = column.Title
	}

	if err := writer.Write(record); err != nil {
		return nil, err
	}

	for _, row := range table.AllCells {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		for i, cell := range row {
			record[i] = cell.Text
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
