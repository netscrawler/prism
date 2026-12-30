package duck_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.16.1 № 037.
func TestDateTimeParseOffsets(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	const query = `SELECT * FROM (VALUES
		('2026-12-28T00:15:00-23:59'),
		('0000-01-01T00:00:00+00:01'),
		('9999-12-31T23:59:59-00:01'),
		('2026-12-28T00:15:00'),
		('2026-12-28T00:15:00Z'),
		('2026-12-28T00:15:00+0300'),
		('2026-12-28T00:15:00+24:00'),
		('2026-12-28T00:15:00+03:60'),
		('2026-12-28T00:15:00+03:70')
	) t("дата""")`

	_, err = s.Materialize(ctx, "orders", query)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.dt.parse",
		Column:    `дата"`,
		Format:    "%Y-%m-%dT%H:%M:%S%z",
	}
	out, err := s.TransformString(ctx, "parsed", "orders", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{{Name: rule.Column, Type: table.DateTime}},
		out.Columns,
	)
	require.Len(t, out.Rows, 9)
	require.Equal(
		t,
		time.Date(2026, 12, 29, 0, 14, 0, 0, time.UTC),
		out.Rows[0][0],
	)

	for _, row := range out.Rows[1:] {
		require.Nil(t, row[0])
	}

	_, err = s.Materialize(ctx, "empty", query+" WHERE false")
	require.NoError(t, err)

	empty, err := s.TransformString(ctx, "no_rows", "empty", rule)
	require.NoError(t, err)
	require.Empty(t, empty.Rows)
	require.Equal(t, out.Columns, empty.Columns)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "orders", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.16.2 № 037.
func TestDateTimeFormat(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	const query = `SELECT TIMESTAMPTZ '2024-02-29 00:15:00+03' AS "дата"""`

	source, err := s.Materialize(ctx, "orders", query)
	require.NoError(t, err)

	rule := duck.StringRule{
		Operation: "xf.dt.format",
		Column:    `дата"`,
		Format:    "%Y-%m-%dT%H:%M:%S%z",
	}
	out, err := s.TransformString(ctx, "formatted", "orders", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"2024-02-28T21:15:00+00:00"}}, out.Rows)

	parse := rule

	parse.Operation = "xf.dt.parse"

	parsed, err := s.TransformString(ctx, "parsed", "formatted", parse)
	require.NoError(t, err)
	require.Equal(t, source.Rows, parsed.Rows)

	_, err = s.Materialize(ctx, "empty", query+`, DATE '2024-02-29' AS day,
		TIMESTAMP '2024-02-29 00:15:00' AS local_time, 42 AS id, '2024-02-29' AS raw WHERE false`)
	require.NoError(t, err)

	empty, err := s.TransformString(ctx, "no_rows", "empty", rule)
	require.NoError(t, err)
	require.Empty(t, empty.Rows)
	require.Equal(t, table.String, empty.Columns[0].Type)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "orders", rule)
	require.ErrorIs(t, err, context.Canceled)

	for _, tc := range []struct{ field, format string }{
		{"day", rule.Format},
		{"local_time", rule.Format},
		{"raw", ""},
		{"id", ""},
		{rule.Column, "%Q"},
		{rule.Column, "%Y"},
	} {
		rule.Column, rule.Format = tc.field, tc.format
		_, err = s.TransformString(ctx, "bad", "empty", rule)
		require.Error(t, err, tc.field, tc.format)
	}
}

// @D11.16.3 № 037.
func TestDateTimeExtract(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "orders", `SELECT DATE '2024-02-29' AS "дата""",
		TIMESTAMP '2023-01-01 14:15:16' AS created, 42 AS id`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.extract", OutputColumn: "part"}
	for _, tc := range []struct {
		column, unit string
		want         int64
	}{
		{`дата"`, "dayofyear", 60},
		{`дата"`, "hour", 0},
		{`дата"`, "minute", 0},
		{`дата"`, "second", 0},
		{"created", "year", 2023},
		{"created", "quarter", 1},
		{"created", "month", 1},
		{"created", "week", 52},
		{"created", "dayofweek", 0},
		{"created", "isodow", 7},
		{"created", "hour", 14},
		{"created", "minute", 15},
		{"created", "second", 16},
	} {
		rule.Column, rule.Unit = tc.column, tc.unit

		out, extractErr := s.TransformString(
			ctx,
			tc.column+tc.unit,
			"orders",
			rule,
		)
		require.NoError(t, extractErr)
		require.Equal(t, tc.want, out.Rows[0][3], tc.unit)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "orders", rule)
	require.ErrorIs(t, err, context.Canceled)

	rule.Unit = "decade"
	_, err = s.TransformString(ctx, "bad", "orders", rule)
	require.Error(t, err)

	rule.Column, rule.Unit = "id", "day"
	_, err = s.TransformString(ctx, "bad", "orders", rule)
	require.Error(t, err)
}

// @D11.16.4 № 037.
func TestDateTimeDiff(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	const query = `SELECT TIMESTAMP '2023-12-31 23:59:59' AS "начало""",
		DATE '2024-01-08' AS "end", TIMESTAMPTZ '2024-01-08 00:30:00+03:00' AS moment`

	_, err = s.Materialize(ctx, "tickets", query)
	require.NoError(t, err)

	rule := duck.DateDiffRule{
		StartColumn:  `начало"`,
		EndColumn:    "end",
		OutputColumn: `итог"`,
	}
	for _, tc := range []struct {
		unit string
		want int64
	}{
		{"year", 1},
		{"quarter", 1},
		{"month", 1},
		{"week", 1},
		{"day", 8},
		{"hour", 169},
		{"minute", 10081},
		{"second", 604801},
		{"dayofweek", 8},
		{"isodow", 8},
		{"dayofyear", 8},
		{"epoch", 604801},
	} {
		rule.Unit = tc.unit

		out, diffErr := s.DateDiff(ctx, tc.unit, "tickets", rule)
		require.NoError(t, diffErr)
		require.Equal(t, rule.OutputColumn, out.Columns[3].Name)
		require.Equal(t, tc.want, out.Rows[0][3], tc.unit)
	}

	rule.StartColumn, rule.Unit = "moment", "minute"

	out, err := s.DateDiff(ctx, "minutes", "tickets", rule)
	require.NoError(t, err)
	require.Equal(t, int64(150), out.Rows[0][3])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.DateDiff(cancelled, "cancelled", "tickets", rule)
	require.ErrorIs(t, err, context.Canceled)

	_, err = s.Materialize(
		ctx,
		"empty",
		query+`, 1 AS id, '2024-01-08' AS raw WHERE false`,
	)
	require.NoError(t, err)

	out, err = s.DateDiff(ctx, "empty_result", "empty", rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows)
	require.Equal(t, rule.OutputColumn, out.Columns[5].Name)
	require.Equal(t, table.Integer, out.Columns[5].Type)

	for _, invalid := range []duck.DateDiffRule{
		{StartColumn: "id", EndColumn: "end"},
		{StartColumn: "moment", EndColumn: "raw"},
		{StartColumn: "moment", EndColumn: "end", Unit: "decade"},
	} {
		_, err = s.DateDiff(ctx, "bad", "empty", invalid)
		require.Error(t, err, invalid)
	}
}

// @D11.16.5 № 037.
func TestDateTimeAdd(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(
		ctx,
		"orders",
		`SELECT DATE '2024-01-31' AS "дата"""`,
	)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.add", Column: `дата"`}
	for _, tc := range []struct {
		unit, want string
	}{
		{"year", "2025-01-31 00:00:00"},
		{"quarter", "2024-04-30 00:00:00"},
		{"month", "2024-02-29 00:00:00"},
		{"week", "2024-02-07 00:00:00"},
		{"day", "2024-02-01 00:00:00"},
		{"hour", "2024-01-31 01:00:00"},
		{"minute", "2024-01-31 00:01:00"},
		{"second", "2024-01-31 00:00:01"},
	} {
		rule.Unit = tc.unit

		out, shiftErr := s.TransformString(ctx, tc.unit, "orders", rule)
		require.NoError(t, shiftErr)

		want, parseErr := time.Parse(time.DateTime, tc.want)
		require.NoError(t, parseErr)
		require.Equal(t, want, out.Rows[0][0], tc.unit)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "orders", rule)
	require.ErrorIs(t, err, context.Canceled)

	rule.Unit = "epoch"
	_, err = s.TransformString(ctx, "bad", "orders", rule)
	require.Error(t, err)

	rule.Unit = "year"
	// Сдвиг от 2024 года за пределы 0000–9999 не представим в JSON.
	for _, amount := range []float64{0.5, -2147483648, 2147483647, -2025, 7976} {
		rule.Amount = &amount
		_, err = s.TransformString(ctx, "bad", "orders", rule)
		require.Error(t, err)
	}
}

// @D11.16.6 № 037.
func TestDateTimeTrunc(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", `SELECT DATE '2024-05-05' AS "дата""",
		TIMESTAMP '2024-05-05 13:15:55.989' AS sold`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.trunc", OutputColumn: "period"}
	for _, tc := range []struct{ field, unit, want string }{
		{`дата"`, "year", "2024-01-01 00:00:00"},
		{`дата"`, "quarter", "2024-04-01 00:00:00"},
		{`дата"`, "month", "2024-05-01 00:00:00"},
		{`дата"`, "week", "2024-04-29 00:00:00"},
		{"sold", "day", "2024-05-05 00:00:00"},
		{"sold", "hour", "2024-05-05 13:00:00"},
		{"sold", "minute", "2024-05-05 13:15:00"},
		{"sold", "second", "2024-05-05 13:15:55"},
		{"sold", "dayofweek", "2024-05-05 00:00:00"},
		{"sold", "isodow", "2024-05-05 00:00:00"},
		{"sold", "dayofyear", "2024-05-05 00:00:00"},
		{"sold", "epoch", "2024-05-05 13:15:55"},
	} {
		rule.Column, rule.Unit = tc.field, tc.unit

		out, truncErr := s.TransformString(ctx, tc.unit, "sales", rule)
		require.NoError(t, truncErr)

		want, parseErr := time.Parse(time.DateTime, tc.want)
		require.NoError(t, parseErr)
		require.Equal(t, want, out.Rows[0][2], tc.unit)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	rule.Unit = "decade"
	_, err = s.TransformString(ctx, "bad", "sales", rule)
	require.Error(t, err)
}

func TestDateTimeTruncBoundaries(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "sales", `SELECT DATE 'infinity' AS d,
		TIMESTAMP '-infinity' AS ts, TIMESTAMPTZ 'infinity' AS tz,
		TIMESTAMP_NS '1969-12-31 23:59:59.999999999' AS before_epoch,
		TIMESTAMP_NS '2024-12-31 23:59:59.999999999' AS before_midnight,
		NULL::TIMESTAMPTZ AS missing`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.trunc", OutputColumn: "period"}
	for _, column := range []string{"d", "ts", "tz"} {
		rule.Column = column

		_, truncErr := s.TransformString(ctx, "bad_"+column, "sales", rule)
		require.Error(t, truncErr, column)
	}

	for _, tc := range []struct {
		column, unit string
		want         any
	}{
		{"before_epoch", "second", time.Date(1969, 12, 31, 23, 59, 59, 0, time.UTC)},
		{"before_midnight", "day", time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)},
		{"missing", "day", nil},
	} {
		rule.Column, rule.Unit = tc.column, tc.unit

		out, truncErr := s.TransformString(
			ctx,
			"result_"+tc.column,
			"sales",
			rule,
		)
		require.NoError(t, truncErr)
		require.Equal(t, tc.want, out.Rows[0][6], tc.column)
	}
}

// @D11.16.7 № 037.
func TestDateTimeZone(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	require.NoError(t, s.Exec(ctx, "SET TimeZone = 'Asia/Tokyo'"))

	_, err = s.Materialize(ctx, "sales", `SELECT DATE 'infinity' AS d,
		TIMESTAMP '-infinity' AS ts, TIMESTAMPTZ 'infinity' AS tz,
		DATE '0000-01-01' AS early_date,
		TIMESTAMPTZ '9999-12-31 23:00:00+00' AS late_instant,
		TIMESTAMP_NS '1969-12-31 23:59:59.999999999' AS before_epoch,
		TIMESTAMP '9999-12-31 23:00:00' AS valid_end,
		TIMESTAMP '2024-03-10 02:30:00' AS spring,
		TIMESTAMP '2024-11-03 01:30:00' AS autumn,
		TIMESTAMPTZ '2024-01-01 01:00:00+00' AS instant`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.tz", Timezone: "Europe/Moscow"}
	for _, column := range []string{"d", "ts", "tz", "early_date", "late_instant"} {
		rule.Column = column

		_, zoneErr := s.TransformString(ctx, "bad_"+column, "sales", rule)
		require.Error(t, zoneErr, column)
	}

	for _, tc := range []struct {
		index              int
		column, zone, want string
	}{
		{5, "before_epoch", "UTC", "1969-12-31 23:59:59.999999"},
		{6, "valid_end", "UTC", "9999-12-31 23:00:00"},
		{7, "spring", "America/New_York", "2024-03-10 07:30:00"},
		{8, "autumn", "America/New_York", "2024-11-03 06:30:00"},
		{9, "instant", "America/New_York", "2023-12-31 20:00:00"},
	} {
		rule.Column, rule.Timezone = tc.column, tc.zone

		out, zoneErr := s.TransformString(
			ctx,
			"result_"+tc.column,
			"sales",
			rule,
		)
		require.NoError(t, zoneErr)

		want, parseErr := time.Parse(time.DateTime, tc.want)
		require.NoError(t, parseErr)
		require.Equal(t, want, out.Rows[0][tc.index], tc.column)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	_, err = s.Materialize(
		ctx,
		"empty_sales",
		"SELECT instant FROM sales WHERE false",
	)
	require.NoError(t, err)

	rule.Timezone = "Bad/Zone"
	_, err = s.TransformString(ctx, "bad", "empty_sales", rule)
	require.Error(t, err)
}

// @D11.16.8 № 037.
func TestDateTimeBin(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	require.NoError(t, s.Exec(ctx, "SET TimeZone = 'Asia/Tokyo'"))

	_, err = s.Materialize(ctx, "sales", `SELECT
		TIMESTAMP_NS '1969-12-31 23:59:59.999999999' AS before_epoch,
		TIMESTAMPTZ '1970-01-01 02:59:59+03' AS instant,
		TIMESTAMPTZ 'infinity' AS unbounded,
		DATE '9999-12-31' AS latest`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.bin", Column: "before_epoch"}
	out, err := s.TransformString(ctx, "minutes", "sales", rule)
	require.NoError(t, err)
	require.Equal(t, time.Unix(-300, 0).UTC(), out.Rows[0][0])

	rule.Column, rule.Unit, rule.Count = "instant", "day", new(2.0)
	out, err = s.TransformString(ctx, "days", "sales", rule)
	require.NoError(t, err)
	require.Equal(
		t,
		time.Date(1969, 12, 30, 0, 0, 0, 0, time.UTC),
		out.Rows[0][1],
	)

	rule.Column = "unbounded"
	_, err = s.TransformString(ctx, "bad", "sales", rule)
	require.Error(t, err)

	rule.Column, rule.Count = "latest", new(100_000_000.0)
	out, err = s.TransformString(ctx, "largest", "sales", rule)
	require.NoError(t, err)
	require.Equal(t, time.Unix(0, 0).UTC(), out.Rows[0][3])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)

	for _, count := range []float64{-1, 0, 1.5, 100_000_001} {
		rule.Count = &count
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err)
	}

	rule.Count, rule.Unit = nil, "month"
	_, err = s.TransformString(ctx, "bad", "sales", rule)
	require.Error(t, err)
}

// @D11.16.9 № 037.
func TestDateTimeNow(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	require.NoError(t, s.Exec(ctx, "SET TimeZone = 'Asia/Tokyo'"))

	_, err = s.Materialize(ctx, "src", "SELECT 1 AS id")
	require.NoError(t, err)

	out, err := s.AddColumn(ctx, "stamped", "src", duck.AddColumnRule{
		Column: `loaded"at`, RunTime: time.Unix(0, -1),
	})
	require.NoError(t, err)
	require.Equal(t, time.UnixMicro(-1).UTC(), out.Rows[0][1])
}

// @D11.16.10 № 037.
func TestDateTimeEpoch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	require.NoError(t, s.Exec(ctx, "SET TimeZone = 'Asia/Tokyo'"))

	_, err = s.Materialize(ctx, "sales", `SELECT
		TIMESTAMP_NS '1969-12-31 23:59:59.999999999' AS before_epoch,
		TIMESTAMPTZ '1970-01-01 00:00:00.5+03' AS instant,
		TIMESTAMPTZ 'infinity' AS unbounded, DATE '-infinity' AS early,
		'NaN'::DOUBLE AS nan_value, 'inf'::FLOAT AS inf_value,
		-62167219200.0000005 AS too_early, 253402300799.9999995 AS too_late,
		18446744073709551616::UHUGEINT AS overflow_value`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.dt.epoch"}
	for i, column := range []string{"before_epoch", "instant"} {
		rule.Column = column

		out, epochErr := s.TransformString(ctx, column, "sales", rule)
		require.NoError(t, epochErr)

		part, partErr := s.TransformString(
			ctx,
			column+"_part",
			"sales",
			duck.StringRule{
				Operation: "xf.dt.extract", Column: column, Unit: "epoch",
			},
		)
		require.NoError(t, partErr)
		require.Equal(t, part.Rows[0][i], out.Rows[0][i])
	}

	for _, column := range []string{"unbounded", "early"} {
		rule.Column = column
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err, column)
	}

	rule.Mode, rule.Column = "from", "instant"

	restored, err := s.TransformString(ctx, "restored", "instant", rule)
	require.NoError(t, err)
	require.Equal(t, time.UnixMicro(-10799500000).UTC(), restored.Rows[0][1])

	_, err = s.Materialize(ctx, "seconds", `SELECT unnest([
		1700000000.0000004::DOUBLE, -1700000000.0000004::DOUBLE, 253402300799.99994::DOUBLE
	]) AS sec`)
	require.NoError(t, err)

	rule.Column = "sec"

	rounded, err := s.TransformString(ctx, "rounded", "seconds", rule)
	require.NoError(t, err)
	require.Equal(t, [][]any{
		{time.Unix(1700000000, 0).UTC()},
		{time.Unix(-1700000000, 0).UTC()},
		{time.UnixMicro(253402300799999939).UTC()},
	}, rounded.Rows)

	for _, column := range []string{"instant", "nan_value", "inf_value", "too_early", "too_late", "overflow_value"} {
		rule.Column = column
		_, err = s.TransformString(ctx, "bad", "sales", rule)
		require.Error(t, err, column)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "sales", rule)
	require.ErrorIs(t, err, context.Canceled)
}
