package duck_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.12.2 № 037.
func TestSessionize(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('A','2500-01-01 11:00:01'), ('B','2500-01-01 10:30:00'),
 ('A','2500-01-01T10:00:00Z'), ('A','2500-01-02T09:59:00+23:59'),
 ('A','2500-01-01T10:30:00')) t(grp,ts)`)
	require.NoError(t, err)

	rule := duck.SessionizeRule{TimeColumn: "ts", GroupBy: []string{"grp"}}
	for _, tc := range []struct{ unit, gap string }{{"", "30"}, {"seconds", "1800"}, {"hours", "0.5"}} {
		rule.GapUnit = tc.unit
		rule.Gap = json.Number(tc.gap)

		out, runErr := s.Sessionize(ctx, "out"+tc.unit, "src", input, rule)
		require.NoError(t, runErr)
		require.Equal(
			t,
			[]table.Column{
				{Name: "session_id", Type: table.Integer},
				{Name: "session_seq", Type: table.Integer},
			},
			out.Columns[2:],
		)

		for i, want := range [][2]int64{{2, 1}, {1, 1}, {1, 1}, {1, 2}, {1, 3}} {
			require.Equal(t, input.Rows[i], out.Rows[i][:2])
			require.Equal(t, []any{want[0], want[1]}, out.Rows[i][2:])
		}
	}

	for gap, want := range map[json.Number]int64{"1e309": 1, "1e-400": 3} {
		out, runErr := s.Sessionize(ctx, "limit"+gap.String(), "src", input,
			duck.SessionizeRule{TimeColumn: "ts", Gap: gap})
		require.NoError(t, runErr)
		require.Equal(t, want, out.Rows[0][2])
	}

	for i, query := range []string{
		`SELECT * FROM (VALUES ('2000-01-01T00:00:00.000000001Z'), ('2000-01-01T00:00:00.290000001Z'), ('2000-01-01T00:00:00.580000002Z')) t(ts)`,
		`SELECT make_timestamp_ns(i) ts FROM (VALUES (1),(290000001),(580000002)) t(i)`,
	} {
		source := "times" + strconv.Itoa(i)
		in, loadErr := s.Materialize(ctx, source, query)
		require.NoError(t, loadErr)

		if i == 1 {
			require.NoError(t, s.Register(ctx, "truncated", in))

			_, err = s.Sessionize(
				ctx,
				"bad",
				"truncated",
				in,
				duck.SessionizeRule{TimeColumn: "ts", Gap: "1"},
			)
			require.Error(t, err)
		}

		out, runErr := s.Sessionize(
			ctx,
			"out"+source,
			source,
			in,
			duck.SessionizeRule{
				TimeColumn:    "ts",
				Gap:           "0.29",
				GapUnit:       "seconds",
				EmitSeq:       new(false),
				SeqColumn:     "TS",
				SessionColumn: "pos",
			},
		)
		require.NoError(t, runErr)
		require.Len(t, out.Columns, 2)
		require.Equal(t, "pos", out.Columns[1].Name)

		for j, want := range []int64{1, 1, 2} {
			require.Equal(t, want, out.Rows[j][1])
		}
	}

	empty, err := s.Materialize(ctx, "empty", "SELECT * FROM src WHERE false")
	require.NoError(t, err)

	out, err := s.Sessionize(ctx, "good", "empty", empty, rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows)
	require.Len(t, out.Columns, 4)

	for _, name := range []string{"TS", "SESSION_SEQ"} {
		rule.SessionColumn = name
		_, err = s.Sessionize(ctx, "bad", "empty", empty, rule)
		require.Error(t, err)
	}

	for i, expr := range []string{"NULL::TIMESTAMP", "'infinity'::TIMESTAMP_NS", "'not-a-time'", "'2020-01-01T00:00:00.0000000001Z'", "1 WHERE false"} {
		source := "bad" + strconv.Itoa(i)
		in, loadErr := s.Materialize(ctx, source, "SELECT "+expr)
		require.NoError(t, loadErr)

		_, err = s.Sessionize(
			ctx,
			"bad",
			source,
			in,
			duck.SessionizeRule{TimeColumn: in.Columns[0].Name, Gap: "30"},
		)
		require.Error(t, err)
	}

	big, err := s.Materialize(
		ctx,
		"big",
		"SELECT i<100000 g, TIMESTAMP '2500-01-01' ts FROM range(100001) t(i)",
	)
	require.NoError(t, err)

	rule = duck.SessionizeRule{TimeColumn: "ts", Gap: "1"}
	_, err = s.Sessionize(ctx, "limited", "big", big, rule)
	require.ErrorContains(t, err, "100000")

	rule.GroupBy = []string{"g"}
	out, err = s.Sessionize(ctx, "limited", "big", big, rule)
	require.NoError(t, err)
	require.Equal(t, int64(100000), out.Rows[99999][3])
	require.Equal(t, int64(1), out.Rows[100000][3])
}
