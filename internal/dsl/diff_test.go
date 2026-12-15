package dsl_test

import (
	"encoding/json"
	"testing"

	"support_bot/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDiff(t *testing.T) {
	t.Parallel()

	const (
		before = `{"nodes":["old"],"x-ui":{"a~/b":1,"removed":null}}`
		after  = `{"evaluation":null,"nodes":["new"],"x-ui":{"a~/b":2}}`
	)

	got, err := json.Marshal(dsl.Diff([]byte(before), []byte(after)))
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"path":"/evaluation","old_present":false,"new_present":true,"old_value":null,"new_value":null},
		{"path":"/nodes","old_present":true,"new_present":true,"old_value":["old"],"new_value":["new"]},
		{"path":"/x-ui/a~0~1b","old_present":true,"new_present":true,"old_value":1,"new_value":2},
		{"path":"/x-ui/removed","old_present":true,"new_present":false,"old_value":null,"new_value":null}
	]`, string(got))
}

func TestDiffComparesNumbersExactly(t *testing.T) {
	t.Parallel()

	const (
		before = `{"same":[{"x":1.00,"y":1e9999999999999999999999},-0],"n":9007199254740992}`
		after  = `{"same":[{"y":10e9999999999999999999998,"x":1e0},0],"n":9007199254740993}`
	)

	got := dsl.Diff([]byte(before), []byte(after))
	require.Equal(t, []dsl.Change{{
		Path:       "/n",
		OldPresent: true,
		NewPresent: true,
		OldValue:   json.Number("9007199254740992"),
		NewValue:   json.Number("9007199254740993"),
	}}, got)
	require.NotNil(t, dsl.Diff([]byte(before), []byte(before)))
	require.Nil(t, dsl.Diff([]byte(before), []byte(after+" {}")))
}
