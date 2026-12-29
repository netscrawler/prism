package artifact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/google/uuid"
)

const (
	TableFormat = "prism_table"
)

type tableBuffer struct {
	bytes.Buffer

	limit int64
}

func (b *tableBuffer) Write(p []byte) (int, error) {
	if int64(len(p)) > b.limit-int64(b.Len()) {
		return 0, io.ErrShortBuffer
	}

	return b.Buffer.Write(p)
}

// NewTable сохраняет схему и строки по отдельности, чтобы читать только запрошенную выборку.
func NewTable(
	ctx context.Context,
	node, name string,
	data *table.Table,
	maxBytes int64,
) (pipeline.Artifact, error) {
	buf := tableBuffer{limit: maxBytes}

	enc := json.NewEncoder(&buf)

	if err := enc.Encode(data.Columns); err != nil {
		return pipeline.Artifact{}, err
	}

	for _, row := range data.Rows {
		if err := ctx.Err(); err != nil {
			return pipeline.Artifact{}, err
		}

		if err := enc.Encode(row); err != nil {
			return pipeline.Artifact{}, err
		}
	}

	return pipeline.Artifact{
		ID:          uuid.New(),
		NodeID:      node,
		Name:        name,
		Format:      TableFormat,
		ContentType: "application/x-ndjson",
		Bytes:       buf.Bytes(),
	}, nil
}

// ReadTable восстанавливает типы без преобразования целых чисел в float64.
func ReadTable(
	ctx context.Context,
	file io.Reader,
	rows int64,
) (*table.Table, error) {
	dec := json.NewDecoder(file)
	data := &table.Table{Rows: [][]any{}}

	if err := dec.Decode(&data.Columns); err != nil {
		return nil, err
	}

	for int64(len(data.Rows)) < rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var raw []json.RawMessage

		if err := dec.Decode(&raw); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}

		row, err := pipeline.DecodeRow(data.Columns, raw)
		if err != nil {
			return nil, err
		}

		data.Rows = append(data.Rows, row)
	}

	return data, nil
}
