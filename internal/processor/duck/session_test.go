package duck_test

import (
	"path/filepath"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

func TestSessionMaterializesTypedResults(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })

	got, err := s.Materialize(ctx, "typed", `SELECT
		1.25::DECIMAL(18,2) AS decimal, 9223372036854775808::HUGEINT AS huge,
		1.5::FLOAT AS floating, 2::UINTEGER AS integer, true AS bool,
		DATE '2026-01-02' AS date, TIMESTAMP_NS '2026-01-02 00:00:00.123456789' AS timestamp,
		INTERVAL '1 month 2 days 3 microseconds' AS duration, [1, NULL] AS list,
		{'item': 1} AS struct, MAP {1: 'one'} AS map, '{"raw":true}'::JSON AS json,
		NULL::BIGINT AS absent;`)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "decimal", Type: table.Number},
		{Name: "huge", Type: table.Number},
		{Name: "floating", Type: table.Number},
		{Name: "integer", Type: table.Integer},
		{Name: "bool", Type: table.Boolean},
		{Name: "date", Type: table.Date},
		{Name: "timestamp", Type: table.DateTime},
		{Name: "duration", Type: table.Duration},
		{Name: "list", Type: table.String},
		{Name: "struct", Type: table.String},
		{Name: "map", Type: table.String},
		{Name: "json", Type: table.String},
		{Name: "absent", Type: table.Integer},
	}, got.Columns)
	require.Equal(t, [][]any{
		{
			1.25,
			float64(9223372036854775808),
			1.5,
			int64(2),
			true,
			time.Date(
				2026,
				1,
				2,
				0,
				0,
				0,
				0,
				time.UTC,
			),
			time.Date(2026, 1, 2, 0, 0, 0, 123456789, time.UTC),
			32*24*time.Hour + 3*time.Microsecond,
			"[1,null]",
			`{"item":1}`,
			`{"1":"one"}`,
			`{"raw":true}`,
			nil,
		},
	}, got.Rows)

	_, err = s.Materialize(
		ctx,
		"bad",
		"SELECT 'bytes'::BLOB AS value WHERE false",
	)
	require.ErrorContains(t, err, "BLOB")

	_, err = s.Materialize(ctx, "bad", "SELECT 1 AS value; DROP TABLE typed")
	require.Error(t, err)

	retry, err := s.Materialize(ctx, "bad", "SELECT 1 AS value")
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, retry.Rows)
}

func TestSessionRegistersInputsOnce(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })

	source := &table.Table{
		Columns: []table.Column{
			{Name: `elapsed"time`, Type: table.Duration},
			{Name: "amount", Type: table.Number},
		},
		Rows: [][]any{{time.Second, 1.25}},
	}
	require.NoError(t, s.Register(ctx, `source"table`, source))

	_, err = s.Materialize(
		ctx,
		"a",
		`SELECT "elapsed""time" AS duration, amount::DECIMAL(18,2) AS amount FROM "source""table"`,
	)
	require.NoError(t, err)

	source.Rows[0][1] = 100.0
	require.NoError(t, s.Register(ctx, `source"table`, source))

	got, err := s.Materialize(
		ctx,
		"b",
		`SELECT a.duration, a.amount + s.amount AS total,
		typeof(a.amount) AS original_type FROM a CROSS JOIN "source""table" s`,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{time.Second, 2.5, "DECIMAL(18,2)"}}, got.Rows)

	invalid := &table.Table{
		Columns: source.Columns,
		Rows:    [][]any{{time.Second}},
	}
	require.Error(t, s.Register(ctx, "retry", invalid))
	require.NoError(t, s.Register(ctx, "retry", source))
}

func TestSessionAppliesSettings(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	workdir := filepath.Join(t.TempDir(), "job '123'")
	s, err := duck.NewSession(
		ctx,
		workdir,
		duck.Config{Threads: 2, MemoryLimit: "256MiB"},
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })

	got, err := s.Materialize(
		ctx,
		"settings",
		`SELECT current_setting('threads') AS threads,
		current_setting('memory_limit') AS memory, current_setting('temp_directory') AS directory,
        current_setting('enable_external_access') AS external_access`,
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(2), "256.0 MiB", filepath.Join(workdir, "duck"), false}},
		got.Rows,
	)

	_, err = duck.NewSession(ctx, workdir, duck.Config{Threads: -1})
	require.ErrorContains(t, err, "duckdb.threads")

	_, err = duck.NewSession(ctx, workdir, duck.Config{MemoryLimit: "1 wrong"})
	require.ErrorContains(t, err, "duckdb.memory_limit")
}

func TestReadSQLDecimalTypes(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })

	const query = `SELECT -0.010::DECIMAL(4,3) AS small_amount,
		99999999999999999999999999999999999999::DECIMAL(38,0) AS large_amount,
		NULL::DECIMAL(9,4) AS missing, 1.25::DOUBLE AS approximate`

	data, _, err := s.ReadSQL(ctx, query, nil, 1)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{
			{"-0.010", "99999999999999999999999999999999999999", nil, 1.25},
		},
		data.Rows,
	)
	require.NoError(t, s.Register(ctx, "amounts", data))

	again, _, err := s.ReadSQL(ctx, "SELECT * FROM amounts", nil, 1)
	require.NoError(t, err)
	require.Equal(t, data, again)
}
