package pipeline

import (
	"encoding/json"
	"errors"
	"io"
	"time"

	"prism/internal/export/table"
	"prism/internal/params"
)

var errPreviewTable = errors.New("invalid preview table")

// ReadPreviewTables восстанавливает типы ячеек артефакта до вычисления CEL и форматирования.
func ReadPreviewTables(file io.Reader) (map[string]table.Table, error) {
	var sample struct {
		Tables []previewTable `json:"tables"`
	}

	if err := json.NewDecoder(file).Decode(&sample); err != nil {
		return nil, err
	}

	tables := make(map[string]table.Table, len(sample.Tables))
	for _, data := range sample.Tables {
		if len(data.Rows) > previewRowLimit ||
			params.IsSQLTableName(data.Name) {
			return nil, errPreviewTable
		}

		value, err := data.decode()
		if err != nil {
			return nil, err
		}

		tables[data.Name] = value
	}

	return tables, nil
}

type previewTable struct {
	Name    string              `json:"name"`
	Columns []table.Column      `json:"columns"`
	Rows    [][]json.RawMessage `json:"rows"`
}

func readSourceSample(raw []byte, name string) (*table.Table, error) {
	var data previewTable

	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}

	if data.Name != name || len(data.Rows) > sourceSampleLimit {
		return nil, errPreviewTable
	}

	value, err := data.decode()

	return &value, err
}

func (data previewTable) decode() (table.Table, error) {
	rows := make([][]any, len(data.Rows))
	for i, raw := range data.Rows {
		row, err := DecodeRow(data.Columns, raw)
		if err != nil {
			return table.Table{}, err
		}

		rows[i] = row
	}

	return table.Table{Columns: data.Columns, Rows: rows}, nil
}

// DecodeRow восстанавливает ячейки сохранённой строки по схеме таблицы.
func DecodeRow(columns []table.Column, raw []json.RawMessage) ([]any, error) {
	if len(raw) != len(columns) {
		return nil, errPreviewTable
	}

	row := make([]any, len(raw))
	for j, cell := range raw {
		if string(cell) == "null" {
			continue
		}

		value, err := previewCell(columns[j].Type, cell)
		if err != nil {
			return nil, err
		}

		row[j] = value
	}

	return row, nil
}

func previewCell(kind table.Type, raw json.RawMessage) (any, error) {
	switch kind {
	case table.String:
		return decodeCell[string](raw)
	case table.Boolean:
		return decodeCell[bool](raw)
	case table.Integer:
		return decodeCell[int64](raw)
	case table.Number:
		return decodeCell[float64](raw)
	case table.Date, table.DateTime:
		return decodeCell[time.Time](raw)
	case table.Duration:
		return decodeCell[time.Duration](raw)
	default:
		return nil, errPreviewTable
	}
}

func decodeCell[T any](raw json.RawMessage) (any, error) {
	var v T

	err := json.Unmarshal(raw, &v)

	return v, err
}
