package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"strconv"
	"strings"
	"time"

	"prism/internal/connection"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var externalTypes = map[table.Type]uint32{
	table.String:  pgtype.TextOID,
	table.Integer: pgtype.Int8OID,
	table.Number:  pgtype.Float8OID,
	table.Date:    pgtype.DateOID,
	table.Boolean: pgtype.BoolOID,
	// PostgreSQL хранит доли секунды только до микросекунд.
	table.DateTime: pgtype.TextOID,
	table.Duration: pgtype.Int8OID,
}

func externalTable(id uuid.UUID) pgx.Identifier {
	return pgx.Identifier{
		"prism_datasets",
		"result_" + strings.ReplaceAll(id.String(), "-", ""),
	}
}

func externalTx(
	ctx context.Context,
	cfg connection.PostgresConfig,
	mode pgx.TxAccessMode,
	fn func(pgx.Tx) error,
) error {
	if cfg.ReadOnly == nil || *cfg.ReadOnly || cfg.DSN == "" {
		return connection.ErrNotFound
	}

	config, err := pgx.ParseConfig(cfg.DSN.Value())
	if err != nil {
		return errors.New("invalid dataset storage configuration")
	}

	timeout := cfg.StatementTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	config.RuntimeParams["statement_timeout"] = strconv.FormatInt(
		max(1, timeout.Milliseconds()),
		10,
	)
	// Для сверки с COPY нужны бинарные поля и при default_query_exec_mode=exec в DSN.
	config.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	config.RuntimeParams["search_path"] = "pg_catalog"

	conn, err := pgx.ConnectConfig(ctx, config)
	if err == nil {
		defer conn.Close(ctx)

		err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: mode}, fn)
	}

	if err != nil {
		// Сообщения внешней БД могут содержать реквизиты подключения или данные строк.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return errors.New("dataset storage transaction failed")
	}

	return nil
}

// Сумма вычисляется по бинарным полям PostgreSQL с различимыми NULL и пустой строкой.
//
//nolint:errcheck // По контракту hash.Hash метод Write всегда возвращает nil.
func hashField(h hash.Hash, raw []byte) {
	size := len(raw) + 1
	if raw == nil {
		size = 0
	}

	var frame [8]byte

	binary.BigEndian.PutUint64(frame[:], uint64(size))

	h.Write(frame[:])
	h.Write(raw)
}

func writeExternal(
	ctx context.Context,
	cfg connection.PostgresConfig,
	id uuid.UUID,
	data *table.Table,
) ([]byte, error) {
	name := externalTable(id)
	sum := sha256.New()

	err := externalTx(ctx, cfg, pgx.ReadWrite, func(tx pgx.Tx) error {
		types := tx.Conn().TypeMap()
		names := []string{"_prism_row"}
		fields := []string{"_prism_row bigint not null"}

		for _, col := range data.Columns {
			typ, ok := types.TypeForOID(externalTypes[col.Type])
			if !ok {
				return errors.New("unsupported dataset column")
			}

			names = append(names, col.Name)
			fields = append(
				fields,
				pgx.Identifier{col.Name}.Sanitize()+" "+typ.Name,
			)
		}

		if _, err := tx.Exec(
			ctx,
			"create table "+name.Sanitize()+" ("+strings.Join(fields, ",")+")",
		); err != nil {
			return err
		}

		row := make([]any, len(names))
		buf := make([]byte, 0, 64)
		_, err := tx.CopyFrom(
			ctx,
			name,
			names,
			pgx.CopyFromSlice(len(data.Rows), func(i int) ([]any, error) {
				row[0] = int64(i)
				if len(data.Rows[i]) != len(data.Columns) {
					return nil, errors.New("invalid dataset row")
				}

				for j, col := range data.Columns {
					value := data.Rows[i][j]
					switch v := value.(type) {
					case time.Time:
						if col.Type == table.DateTime {
							value = v.Format(time.RFC3339Nano)
						}

					case time.Duration:
						value = int64(v)
					}

					raw, encodeErr := types.Encode(
						externalTypes[col.Type],
						pgx.BinaryFormatCode,
						value,
						buf[:0],
					)
					if encodeErr != nil {
						return nil, encodeErr
					}

					hashField(sum, raw)

					if len(raw) > cap(buf) {
						buf = raw
					}

					row[j+1] = value
				}

				return row, nil
			}),
		)

		return err
	})
	if err != nil {
		return nil, err
	}

	return sum.Sum(nil), nil
}

func readExternal(
	ctx context.Context,
	cfg connection.PostgresConfig,
	id uuid.UUID,
	columns []table.Column,
	checksum []byte,
) (*table.Table, error) {
	sum := sha256.New()
	data := &table.Table{Columns: columns, Rows: [][]any{}}

	err := externalTx(ctx, cfg, pgx.ReadOnly, func(tx pgx.Tx) error {
		name := externalTable(id).Sanitize()

		rows, err := tx.Query(
			ctx,
			"select * from "+name+" order by _prism_row",
			pgx.QueryResultFormats{pgx.BinaryFormatCode},
		)
		if err != nil {
			return err
		}
		defer rows.Close()

		fields := rows.FieldDescriptions()
		if len(fields) != len(columns)+1 || fields[0].Name != "_prism_row" ||
			fields[0].DataTypeOID != pgtype.Int8OID {
			return errors.New("invalid dataset table")
		}

		for i, col := range columns {
			if fields[i+1].Name != col.Name ||
				fields[i+1].DataTypeOID != externalTypes[col.Type] {
				return errors.New("invalid dataset column")
			}
		}

		for rows.Next() {
			values, rowErr := rows.Values()
			if rowErr != nil {
				return rowErr
			}

			if values[0] != int64(len(data.Rows)) {
				return errors.New("invalid dataset order")
			}

			row := values[1:]
			for i, raw := range rows.RawValues()[1:] {
				hashField(sum, raw)

				switch v := row[i].(type) {
				case int64:
					if columns[i].Type == table.Duration {
						row[i] = time.Duration(v)
					}

				case string:
					if columns[i].Type == table.DateTime {
						row[i], err = time.Parse(time.RFC3339Nano, v)
						if err != nil {
							return err
						}
					}
				}
			}

			data.Rows = append(data.Rows, row)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, err
	}

	if !bytes.Equal(checksum, sum.Sum(nil)) {
		return nil, errors.New("dataset result checksum mismatch")
	}

	return data, nil
}

func dropExternal(
	ctx context.Context,
	cfg connection.PostgresConfig,
	id uuid.UUID,
) error {
	return externalTx(ctx, cfg, pgx.ReadWrite, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "drop table "+externalTable(id).Sanitize())

		return err
	})
}
