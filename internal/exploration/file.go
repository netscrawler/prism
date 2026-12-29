package exploration

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/xuri/excelize/v2"
)

var ErrFileTooLarge = errors.New("exploration file too large")

func readFile(
	ctx context.Context,
	dir, format string,
	input io.Reader,
	limits auth.EffectiveLimits,
) (*table.Table, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	limited := io.LimitReader(input, limits.FileBytes+1)

	body, err := io.ReadAll(io.LimitReader(limited, limits.MemoryBytes+1))
	if err != nil {
		return nil, err
	}

	size := int64(len(body))
	if size > limits.MemoryBytes {
		n, readErr := io.Copy(io.Discard, limited)
		if readErr != nil {
			return nil, readErr
		}

		size += n
	}

	if size > limits.FileBytes {
		return nil, ErrFileTooLarge
	}

	if size > limits.MemoryBytes {
		return nil, ErrLimit
	}

	if len(body) == 0 {
		return nil, ErrInvalidSQL
	}

	var data *table.Table

	switch format {
	case "parquet":
		if int64(len(body)) > limits.TempBytes {
			return nil, ErrLimit
		}

		f, createErr := os.CreateTemp(dir, "*.parquet")
		if createErr != nil {
			return nil, createErr
		}
		defer os.Remove(f.Name())

		_, err = f.Write(body)
		if writeErr := errors.Join(err, f.Close()); writeErr != nil {
			return nil, writeErr
		}

		data, err = duck.ImportParquet(
			ctx,
			f.Name(),
			limits.MemoryBytes,
			limits.Rows+1,
		)

	case "json":
		data, err = readObjects(ctx, body, limits)
	case "xlsx":
		data, err = readWorkbook(ctx, dir, body, limits)
	case "csv", "tsv":
		if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
			return nil, ErrInvalidSQL
		}

		r := csv.NewReader(
			bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))),
		)
		if format == "tsv" {
			r.Comma = '\t'
		}

		if exceedsCSVWidth(body, r.Comma, limits.MemoryBytes) {
			return nil, ErrLimit
		}

		data, err = readCells(ctx, limits, r.Read)

	default:
		return nil, ErrInvalidSQL
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if errors.Is(err, ErrLimit) || errors.Is(err, duck.ErrImportLimit) {
		return nil, ErrLimit
	}

	if err != nil || len(data.Columns) == 0 {
		return nil, ErrInvalidSQL
	}

	if int64(len(data.Rows)) > limits.Rows {
		return nil, ErrLimit
	}

	seen := make(map[string]bool)
	for _, c := range data.Columns {
		key := table.IdentifierKey(c.Name)
		if strings.TrimSpace(key) == "" || strings.ContainsRune(key, 0) ||
			seen[key] {
			return nil, ErrInvalidSQL
		}

		seen[key] = true
	}

	return data, nil
}

// До csv.Read учитываем индексы полей, позиции, строки и описание колонок.
func exceedsCSVWidth(body []byte, comma rune, memory int64) bool {
	const bytesPerColumn = 128

	width := int64(1)
	quoted := false

	for _, b := range body {
		switch rune(b) {
		case '"':
			quoted = !quoted
		case '\n':
			if !quoted {
				width = 1
			}

		case comma:
			if !quoted {
				width++
				if width > memory/bytesPerColumn {
					return true
				}
			}
		}
	}

	return memory < bytesPerColumn
}

// В плотной матрице [][]any одна ячейка занимает как минимум 16 байт на amd64.
func exceedsCellBudget(rows, columns int, memory int64) bool {
	return int64(rows)*int64(columns) > memory/16
}

func readCells(
	ctx context.Context,
	limits auth.EffectiveLimits,
	next func() ([]string, error),
) (*table.Table, error) {
	header, err := next()
	if err != nil || len(header) == 0 {
		return nil, ErrInvalidSQL
	}

	remaining := limits.MemoryBytes
	data := &table.Table{Rows: [][]any{}}

	for _, name := range header {
		remaining -= int64(len(name)) + 32
		if remaining < 0 {
			return nil, ErrLimit
		}

		data.Columns = append(
			data.Columns,
			table.Column{Name: name, Type: table.String},
		)
	}

	for ctx.Err() == nil {
		fields, err := next()
		if errors.Is(err, io.EOF) {
			return data, nil
		}

		if err != nil || len(fields) > len(header) {
			return nil, ErrInvalidSQL
		}

		if len(fields) == 0 {
			continue
		}

		// В XLSX одно значение sharedStrings может использоваться во многих строках.
		for _, field := range fields {
			remaining -= int64(len(field))
		}

		if int64(len(data.Rows)) >= limits.Rows ||
			exceedsCellBudget(
				len(data.Rows)+1,
				len(header),
				remaining,
			) {
			return nil, ErrLimit
		}

		row := make([]any, len(header))
		for i, value := range fields {
			row[i] = value
		}

		data.Rows = append(data.Rows, row)
	}

	return nil, ctx.Err()
}

func readObjects(
	ctx context.Context,
	body []byte,
	limits auth.EffectiveLimits,
) (*table.Table, error) {
	d := jsontext.NewDecoder(bytes.NewReader(body))
	token, startErr := d.ReadToken()

	if startErr != nil || token.Kind() != '[' {
		return nil, ErrInvalidSQL
	}

	var (
		order collector.ColumnOrder
		rows  []map[string]any
	)

	for d.PeekKind() == '{' {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if int64(len(rows)) >= limits.Rows {
			return nil, ErrLimit
		}

		raw, err := d.ReadValue()
		if err != nil {
			return nil, err
		}

		row, err := collector.JSONRecord([]byte(raw), &order)
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
		// Редкие поля превращаются в плотную матрицу при вызове FromMaps.
		if exceedsCellBudget(len(rows), len(order.Names), limits.MemoryBytes) {
			return nil, ErrLimit
		}
	}

	end, err := d.ReadToken()
	if err != nil || end.Kind() != ']' {
		return nil, ErrInvalidSQL
	}

	if _, err = d.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, ErrInvalidSQL
	}

	return table.FromMaps(rows, order.Names)
}

func readWorkbook(
	ctx context.Context,
	dir string,
	body []byte,
	limits auth.EffectiveLimits,
) (*table.Table, error) {
	book, openErr := excelize.OpenReader(
		bytes.NewReader(body),
		excelize.Options{
			TmpDir:            dir,
			UnzipSizeLimit:    limits.MemoryBytes,
			UnzipXMLSizeLimit: limits.MemoryBytes,
		},
	)
	if openErr != nil {
		return nil, ErrInvalidSQL
	}
	defer book.Close()

	if !validWorkbookXML(ctx, book) {
		return nil, ErrInvalidSQL
	}

	sheets := book.GetSheetList()
	if len(sheets) == 0 {
		return nil, ErrInvalidSQL
	}

	rows, openErr := book.Rows(sheets[0])
	if openErr != nil {
		return nil, ErrInvalidSQL
	}
	defer rows.Close()

	return readCells(ctx, limits, func() ([]string, error) {
		if rows.Next() {
			return rows.Columns()
		}

		if e := rows.Error(); e != nil {
			return nil, e
		}

		return nil, io.EOF
	})
}

// Итератор Excelize воспринимает обрыв XML как конец листа.
func validWorkbookXML(ctx context.Context, book *excelize.File) bool {
	valid := true
	book.Pkg.Range(func(key, value any) bool {
		path, ok := key.(string)
		if ok && strings.HasPrefix(path, "xl/worksheets/") &&
			strings.HasSuffix(path, ".xml") {
			data, ok := value.([]byte)

			valid = ok && ctx.Err() == nil &&
				xml.Unmarshal(data, &struct{}{}) == nil
		}

		return valid
	})

	return valid
}
