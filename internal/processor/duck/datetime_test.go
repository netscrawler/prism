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
