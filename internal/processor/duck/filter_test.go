package duck_test

import (
	"strconv"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.03.1 № 037.
func TestFilterOperations(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT id AS __prism_position, txt AS "a""b",
 amount::DECIMAL(18,4) amount, make_timestamp_ns(id) stamp
 FROM (VALUES (1,'50%',99999999999999.1234),(2,'500',99999999999999.1235),(3,NULL,NULL),
 (4,'%_\''a,b',-1)) t(id,txt,amount)`,
	)
	require.NoError(t, err)

	const (
		text = `a"b`
		id   = "__prism_position"
	)

	for i, tc := range []struct {
		column, op string
		values     []string
		ids        []int64
	}{
		{"amount", "eq", []string{"99999999999999.1234"}, []int64{1}},
		{"stamp", "eq", []string{"1970-01-01 00:00:00.000000002"}, []int64{2}},
		{id, "neq", []string{"1"}, []int64{2, 3, 4}},
		{id, "gt", []string{"2"}, []int64{3, 4}},
		{id, "ge", []string{"2"}, []int64{2, 3, 4}},
		{id, "lt", []string{"2"}, []int64{1}},
		{id, "le", []string{"2"}, []int64{1, 2}},
		{id, "between", []string{"2", "3"}, []int64{2, 3}},
		{text, "in", []string{"", `%_\'a,b`}, []int64{4}},
		{text, "not_in", []string{"50%", "500"}, []int64{4}},
		{text, "is_null", nil, []int64{3}},
		{text, "is_not_null", nil, []int64{1, 2, 4}},
		{text, "like", []string{"50%"}, []int64{1, 2}},
		{text, "not_like", []string{"50%"}, []int64{4}},
		{text, "contains", []string{"50%"}, []int64{1}},
		{text, "starts_with", []string{`%_\`}, []int64{4}},
		{text, "ends_with", []string{`\'a,b`}, []int64{4}},
		{text, "eq", []string{"' OR true --"}, nil},
	} {
		out, err := s.Filter(
			ctx,
			"out"+strconv.Itoa(i),
			"src",
			input,
			duck.FilterRule{
				Conditions: []duck.FilterCondition{
					{Column: tc.column, Op: tc.op, Values: tc.values},
				},
			},
		)
		require.NoError(t, err, "%+v", tc)
		require.Equal(t, input.Columns, out.Columns)
		require.Len(t, out.Rows, len(tc.ids), "%+v", tc)

		for j, n := range tc.ids {
			require.Equal(t, input.Rows[n-1], out.Rows[j])
		}
	}
}

func TestFilterEmptyErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(
		ctx,
		"src",
		`SELECT 1 id,1::DECIMAL(8,2) amount, true flag, now() stamp, 0::DOUBLE f WHERE false`,
	)
	require.NoError(t, err)

	for _, tc := range []duck.FilterCondition{
		{Column: "amount", Op: "contains", Values: []string{"1"}},
		{Column: "amount", Op: "ge", Values: []string{"10.001"}},
		{Column: "amount", Op: "eq", Values: []string{"1000000"}},
		{Column: "id", Op: "in", Values: []string{"1", "1.1"}},
		{Column: "id", Op: "eq", Values: []string{"2147483648"}},
		{Column: "flag", Op: "eq", Values: []string{"secret"}},
		{Column: "stamp", Op: "between", Values: []string{"2024-01-01", "secret"}},
		{Column: "f", Op: "eq", Values: []string{"NaN"}},
	} {
		_, err := s.Filter(
			ctx,
			"out",
			"src",
			input,
			duck.FilterRule{
				Mode:       "reject",
				Conditions: []duck.FilterCondition{tc},
			},
		)
		require.Error(t, err, "%+v", tc)
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestFilterTimeLiterals(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	input, err := s.Materialize(ctx, "src", `SELECT
 make_timestamp(0)::TIMESTAMP_S seconds_field, make_timestamp(0)::TIMESTAMP_MS millis,
 make_timestamp(0) micros, make_timestamp_ns(0) nanos, now() zoned,
 INTERVAL 0 SECOND elapsed, DATE '1970-01-01' day_field WHERE false`)
	require.NoError(t, err)

	for i, tc := range []struct {
		column, value string
		valid         bool
	}{
		{"seconds_field", "1970-01-01 00:00:00.1", false},
		{"millis", "1970-01-01 00:00:00.000001", false},
		{"micros", "1970-01-01 00:00:00.000000001", false},
		{"nanos", "1970-01-01 00:00:00.0000000001", false},
		{"zoned", "1970-01-01T00:00:00.0000001+01:00", false},
		{"elapsed", "0.0000001 second", false},
		{"elapsed", "0.0001 milliseconds", false},
		{"elapsed", "00:00:00.0000001", false},
		{"day_field", "1970-01-01 23:00:00", false},
		{"seconds_field", "1970-01-01 00:00:00.000", true},
		{"millis", "1970-01-01 00:00:00.123000", true},
		{"micros", "1970-01-01 00:00:00.123456", true},
		{"nanos", "1970-01-01 00:00:00.123456789", true},
		{"zoned", "1970-01-01T00:00:00.123456+01:00", true},
		{"elapsed", "0.000001 second", true},
		{"elapsed", "00:00:00.000001", true},
		{"elapsed", "1 day 2 hours", true},
		{"day_field", "1970-01-01", true},
	} {
		_, err := s.Filter(
			ctx,
			"out"+strconv.Itoa(i),
			"src",
			input,
			duck.FilterRule{
				Mode: "reject",
				Conditions: []duck.FilterCondition{
					{Column: tc.column, Op: "eq", Values: []string{tc.value}},
				},
			},
		)
		if tc.valid {
			require.NoError(t, err, "%+v", tc)
		} else {
			require.Error(t, err, "%+v", tc)
		}
	}
}
