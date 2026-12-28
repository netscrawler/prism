package duck_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.09.3 № 037.
func TestFillConstants(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	const query = `SELECT NULL::VARCHAR AS "a""b",NULL::DECIMAL(18,4) amount,NULL::BOOLEAN flag,
 NULL::UBIGINT big_id, NULL::INTERVAL duration_field, NULL::INTEGER id,NULL::DOUBLE f,NULL::TIMESTAMP_NS stamp, NULL::INTERVAL elapsed,
 NULL::DATE AS day_field,[1] AS items,1 AS __prism_position`

	input, err := s.Materialize(ctx, "src", query)
	require.NoError(t, err)

	for i, tc := range []struct{ column, value, want string }{
		{`a"b`, " 01' -- ", " 01' -- "},
		{`a"b`, "", ""},
		{"amount", "99999999999999.1234", "99999999999999.1234"},
		{"flag", "false", "false"},
		{"big_id", "9223372036854775807", "9223372036854775807"},
		{"stamp", "2026-01-01 01:02:03.123456789", "2026-01-01 01:02:03.123456789"},
		{"elapsed", "1 second", "00:00:01"},
		{"day_field", "2026-01-01", "2026-01-01"},
	} {
		name := "filled" + strconv.Itoa(i)
		out, fillErr := s.Fill(
			ctx,
			name,
			"src",
			input,
			duck.FillRule{Column: tc.column, Value: &tc.value},
		)
		require.NoError(t, fillErr)
		require.Equal(t, input.Columns, out.Columns)

		column := `"` + strings.ReplaceAll(tc.column, `"`, `""`) + `"`
		next, readErr := s.Materialize(
			ctx,
			"check"+strconv.Itoa(i),
			"SELECT "+column+"::VARCHAR FROM "+name,
		)
		require.NoError(t, readErr)
		require.Equal(t, tc.want, next.Rows[0][0])
	}

	empty, err := s.Materialize(ctx, "empty", query+" WHERE false")
	require.NoError(t, err)

	for column, value := range map[string]string{
		"big_id":         "9223372036854775808",
		"duration_field": "400 years",
		"amount":         "0.00001",
		"id":             "1.5",
		"flag":           "1",
		"f":              "NaN",
		"stamp":          "2026-01-01 00:00:00.1234567891",
		"elapsed":        "0.0000001 second",
		"day_field":      "2026-02-29",
		"items":          "[1]",
	} {
		_, err = s.Fill(
			ctx,
			"bad",
			"empty",
			empty,
			duck.FillRule{Column: column, Value: &value},
		)
		require.Error(t, err, column)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.Fill(
		cancelled,
		"cancelled",
		"src",
		input,
		duck.FillRule{Column: "id", Value: new("1")},
	)
	require.ErrorIs(t, err, context.Canceled)
}
