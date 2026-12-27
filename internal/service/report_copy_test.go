package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCopyConnections(t *testing.T) {
	t.Parallel()

	const local = "@report:b965ba32-c935-488a-a2c2-68b1370de982"

	raw := []byte(
		`{"nodes":[{"connection":"` + local + `","properties":{"n":9999999999999999999}},{"connection":"personal"},{"connection":"` + local + `"}],"x-ui":{ "key": "` + local + `" }}`,
	)

	for _, replacements := range []map[string]string{nil, {local: ""}, {local: local}, {"personal": "other"}, {local: "next", "unused": "other"}} {
		_, err := copyConnections(raw, replacements)
		require.ErrorAs(t, err, new(*ReportValidationError))
	}

	result, err := copyConnections(raw, map[string]string{local: "next"})
	require.NoError(t, err)
	require.JSONEq(
		t,
		`{"nodes":[{"connection":"next","properties":{"n":9999999999999999999}},{"connection":"personal"},{"connection":"next"}],"x-ui":{ "key": "`+local+`" }}`,
		string(result),
	)
	require.Contains(t, string(raw), `"connection":"`+local+`"`)
}
