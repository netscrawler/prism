package duck

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

// Config задаёт ограничения DuckDB на один запуск.
type Config struct {
	MemoryLimit string `comment:"Лимит памяти DuckDB, например 512MiB. Пустое значение использует лимит DuckDB."                                                 env:"PRISM_DUCKDB_MEMORY_LIMIT" yaml:"memory_limit"`
	Threads     int    `comment:"Число потоков DuckDB. Ноль использует число CPU."                                                                               env:"PRISM_DUCKDB_THREADS"      yaml:"threads"`
}

var memoryLimitPattern = regexp.MustCompile(
	`(?i)^\s*\d+(\.\d+)?\s*(B|[KMGT]I?B)\s*$`,
)

// Validate проверяет настройки, используемые при открытии сессии.
func (c Config) Validate() error {
	var errs []error

	if c.Threads < 0 {
		errs = append(errs, errors.New("duckdb.threads: must be non-negative"))
	}

	if c.MemoryLimit != "" && !memoryLimitPattern.MatchString(c.MemoryLimit) {
		errs = append(
			errs,
			errors.New("duckdb.memory_limit: expected a size such as 512MiB"),
		)
	}

	return errors.Join(errs...)
}

// Session хранит таблицы одного запуска на одном соединении DuckDB.
// Методы сессии вызываются последовательно.
type Session struct {
	db             *sql.DB
	conn           *sql.Conn
	registered     map[string]bool
	roundingReady  bool
	stripHTMLReady bool
	expressionID   int
}

// NewSession открывает DuckDB в памяти и размещает временные файлы в workdir/duck.
func NewSession(
	ctx context.Context,
	workdir string,
	cfg Config,
) (*Session, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	if workdir == "" {
		return nil, errors.New("duckdb: run working directory is empty")
	}

	tempDir := filepath.Join(workdir, "duck")
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return nil, fmt.Errorf("duckdb: create temp directory: %w", err)
	}

	session, err := openSession(ctx, "")
	if err != nil {
		return nil, err
	}

	if err := session.configure(ctx, tempDir, cfg); err != nil {
		return nil, errors.Join(err, session.Close())
	}

	return session, nil
}

func openSession(ctx context.Context, dsn string) (*Session, error) {
	db, err := sql.Open("duckdb", dsn)
	if err != nil {
		return nil, fmt.Errorf("duckdb: open database: %w", err)
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}

	return &Session{db: db, conn: conn, registered: make(map[string]bool)}, nil
}

func (s *Session) configure(
	ctx context.Context,
	tempDir string,
	cfg Config,
) error {
	if _, err := s.conn.ExecContext(
		ctx,
		"SET temp_directory = ?",
		tempDir,
	); err != nil {
		return fmt.Errorf("duckdb: set temp_directory: %w", err)
	}

	threads := cfg.Threads
	if threads == 0 {
		threads = runtime.NumCPU()
	}

	if _, err := s.conn.ExecContext(
		ctx,
		"SET threads = ?",
		threads,
	); err != nil {
		return fmt.Errorf("duckdb: set threads: %w", err)
	}

	if cfg.MemoryLimit != "" {
		if _, err := s.conn.ExecContext(
			ctx,
			"SET memory_limit = ?",
			cfg.MemoryLimit,
		); err != nil {
			return fmt.Errorf("duckdb: set memory_limit: %w", err)
		}
	}

	// SQL узлов работает с таблицами запуска внутри DuckDB.
	if _, err := s.conn.ExecContext(
		ctx,
		"SET enable_external_access = false",
	); err != nil {
		return fmt.Errorf("duckdb: disable external access: %w", err)
	}

	return nil
}

// Close закрывает соединение и DuckDB. Рабочим каталогом управляет вызывающая сторона.
func (s *Session) Close() error {
	return errors.Join(s.conn.Close(), s.db.Close())
}

var inputTypes = map[table.Type]string{
	table.String:   typeVarchar,
	table.Integer:  typeBigInt,
	table.Number:   typeDouble,
	table.Boolean:  typeBoolean,
	table.Date:     typeDate,
	table.DateTime: "TIMESTAMPTZ",
	table.Duration: "INTERVAL",
}

// Register создаёт таблицу из данных источника при первом обращении по этому физическому имени.
func (s *Session) Register(
	ctx context.Context,
	name string,
	data *table.Table,
) error {
	return s.register(ctx, name, data, inputTypes)
}

func (s *Session) register(
	ctx context.Context,
	name string,
	data *table.Table,
	types map[table.Type]string,
) error {
	if s.registered[name] {
		return nil
	}

	if data == nil || len(data.Columns) == 0 {
		return ErrCreateTableNoColumnInData
	}

	definitions := make([]string, len(data.Columns))
	for i, col := range data.Columns {
		sqlType, ok := types[col.Type]
		if !ok {
			return fmt.Errorf(
				"duckdb: unsupported input type %q for column %q",
				col.Type,
				col.Name,
			)
		}

		if col.DecimalWidth != 0 {
			sqlType = fmt.Sprintf(
				"DECIMAL(%d,%d)",
				col.DecimalWidth,
				col.DecimalScale,
			)
		}

		definitions[i] = quoteIdentifier(col.Name) + " " + sqlType
	}

	tx, err := s.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // Commit or the operation’s error is returned.

	columns := strings.Join(definitions, ", ")
	if _, err := tx.ExecContext(
		ctx,
		"CREATE TABLE "+quoteIdentifier(name)+" ("+columns+")",
	); err != nil {
		return err
	}

	if err := s.conn.Raw(func(conn any) error {
		driverConn, ok := conn.(driver.Conn)
		if !ok {
			return fmt.Errorf("duckdb: unexpected driver connection %T", conn)
		}

		appender, err := duckdb.NewAppenderFromConn(driverConn, "", name)
		if err != nil {
			return err
		}

		return errors.Join(
			appendRows(ctx, appender, data, types),
			appender.CloseWithCancel(ctx),
		)
	}); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	s.registered[name] = true

	return nil
}

func appendRows(
	ctx context.Context,
	appender *duckdb.Appender,
	data *table.Table,
	types map[table.Type]string,
) error {
	values := make([]driver.Value, len(data.Columns))
	for i, row := range data.Rows {
		if err := ctx.Err(); err != nil {
			return err
		}

		if len(row) != len(values) {
			return fmt.Errorf(
				"duckdb: row %d has %d values, expected %d",
				i+1,
				len(row),
				len(values),
			)
		}

		for j, value := range row {
			switch v := value.(type) {
			case string:
				if col := data.Columns[j]; col.DecimalWidth != 0 {
					unscaled := strings.Replace(v, ".", "", 1)
					digits, ok := new(big.Int).SetString(unscaled, 10)

					if !ok {
						return errors.New("duckdb: invalid decimal")
					}

					value = duckdb.Decimal{
						Width: col.DecimalWidth,
						Scale: col.DecimalScale,
						Value: digits,
					}
				}

			case time.Duration:
				if types[table.Duration] == typeBigInt {
					value = int64(v)
				} else {
					value = duckdb.Interval{Micros: v.Microseconds()}
				}

			case time.Time:
				if data.Columns[j].Type == table.DateTime &&
					types[table.DateTime] == typeVarchar {
					encoded, err := v.UTC().MarshalText()
					if err != nil {
						return err
					}

					value = string(encoded)
				}
			}

			values[j] = value
		}

		if err := appender.AppendRow(values...); err != nil {
			return fmt.Errorf("duckdb: append row %d: %w", i+1, err)
		}
	}

	return nil
}

// Materialize сохраняет SQL-результат в DuckDB и возвращает его типизированное представление.
func (s *Session) Materialize(
	ctx context.Context,
	name, query string,
) (*table.Table, error) {
	return s.MaterializeWithViews(ctx, name, query, nil)
}

// MaterializeWithViews связывает имена входов с физическими таблицами на время запроса.
func (s *Session) MaterializeWithViews(
	ctx context.Context,
	name, query string,
	views map[string]string,
) (*table.Table, error) {
	return s.materialize(ctx, name, query, views, false)
}

func (s *Session) materialize(
	ctx context.Context,
	name, query string,
	views map[string]string,
	decimalText bool,
	args ...driver.NamedValue,
) (*table.Table, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit or the operation’s error is returned.

	aliases := slices.Sorted(maps.Keys(views))
	for _, alias := range aliases {
		view := quoteIdentifier(alias)
		source := quoteIdentifier(views[alias])

		_, viewErr := tx.ExecContext(
			ctx,
			"CREATE TEMP VIEW "+view+" AS SELECT * FROM memory.main."+source,
		)
		if viewErr != nil {
			return nil, viewErr
		}
	}

	quoted := "memory.main." + quoteIdentifier(name)

	err = s.conn.Raw(func(conn any) error {
		driverConn, ok := conn.(*duckdb.Conn)
		if !ok {
			return fmt.Errorf("duckdb: unexpected driver connection %T", conn)
		}

		// The driver can reject multiple statements only with Prepare, which
		// cannot interrupt parsing or planning once started.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		stmt, prepareErr := driverConn.Prepare(
			"CREATE TABLE " + quoted + " AS " + query,
		)
		if prepareErr != nil {
			return prepareErr
		}

		exec, ok := stmt.(driver.StmtExecContext)
		if !ok {
			return errors.Join(
				errors.New(
					"duckdb: statement does not support execution with context",
				),
				stmt.Close(),
			)
		}

		_, execErr := exec.ExecContext(ctx, args)

		return errors.Join(execErr, stmt.Close())
	})
	if err != nil {
		return nil, err
	}

	mode := decimalDouble
	if decimalText {
		mode = decimalString
	}

	result, err := readTable(ctx, tx, quoted, mode)
	if err != nil {
		return nil, err
	}

	for _, alias := range aliases {
		if _, err := tx.ExecContext(
			ctx,
			"DROP VIEW temp.main."+quoteIdentifier(alias),
		); err != nil {
			return nil, err
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return result, nil
}

func (s *Session) begin(ctx context.Context) (*sql.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Statements use ctx. Deferred rollback keeps cleanup synchronous.
	return s.conn.BeginTx(context.WithoutCancel(ctx), nil)
}

// IdentifierKey нормализует регистр только для ASCII, как DuckDB.
func IdentifierKey(name string) string {
	return table.IdentifierKey(name)
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Exec выполняет служебную команду на том же соединении, что и Materialize.
func (s *Session) Exec(ctx context.Context, query string, args ...any) error {
	_, err := s.conn.ExecContext(ctx, query, args...)

	return err
}
