package service

import (
	"errors"
	"math"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"
)

// previous принадлежит этому обновлению и загружен из проверенного Parquet.
func mergeDataset(
	load dsl.IncrementalLoad,
	previous, batch *table.Table,
	position any,
) (*table.Table, any, error) {
	cursor, key := -1, -1
	for i, col := range batch.Columns {
		if col.Name == load.Cursor {
			cursor = i
		}

		if col.Name == load.Key {
			key = i
		}
	}

	if cursor < 0 || (load.Mode == dsl.DatasetUpsert && key < 0) {
		return nil, nil, errors.New("unknown incremental column")
	}

	for _, row := range batch.Rows {
		if len(row) != len(batch.Columns) {
			return nil, nil, errors.New("invalid incremental row")
		}

		switch v := table.ValueKey(row[cursor]).(type) {
		case int64:
			if last, ok := position.(int64); !ok || v > last {
				position = v
			}

		case time.Time:
			// TIMESTAMPTZ в _params обрезает доли микросекунды и повторно выбирает строку.
			if v.Nanosecond()%1000 != 0 {
				return nil, nil, errors.New(
					"округлите позицию загрузки до микросекунд",
				)
			}

			if last, ok := position.(time.Time); !ok || v.After(last) {
				position = v
			}

		default:
			return nil, nil, errors.New("invalid incremental cursor")
		}
	}

	if previous == nil {
		previous = &table.Table{Columns: batch.Columns}
	}

	switch load.Mode {
	case dsl.DatasetAppend:
		previous.Rows = append(previous.Rows, batch.Rows...)
	case dsl.DatasetUpsert:
		if err := upsertDataset(previous, batch, key); err != nil {
			return nil, nil, err
		}

	default:
		return nil, nil, errors.New("unknown incremental mode")
	}

	return previous, position, nil
}

func upsertDataset(previous, batch *table.Table, key int) error {
	pending := make(map[any][]any, len(batch.Rows))
	for _, row := range batch.Rows {
		value := table.ValueKey(row[key])
		switch v := value.(type) {
		case string, int64, bool, time.Time, time.Duration:
		case float64:
			if math.IsNaN(v) {
				return errors.New("invalid numeric upsert key")
			}

		default:
			return errors.New("invalid upsert key")
		}

		if _, exists := pending[value]; exists {
			return errors.New("duplicate upsert key")
		}

		pending[value] = row
	}

	for i, row := range previous.Rows {
		value := table.ValueKey(row[key])
		if replacement, ok := pending[value]; ok {
			previous.Rows[i] = replacement

			delete(pending, value)
		}
	}

	// Новые ключи добавляем в порядке входной порции.
	for _, row := range batch.Rows {
		if _, ok := pending[table.ValueKey(row[key])]; ok {
			previous.Rows = append(previous.Rows, row)
		}
	}

	return nil
}
