package pipeline

import (
	"testing"

	"support_bot/internal/params"

	"github.com/stretchr/testify/require"
)

func TestDashboardDefaultsRequireDefaultParameterSources(t *testing.T) {
	t.Parallel()

	snapshot := Snapshot{Params: params.Snapshot{
		Values:  params.Values{"item": "default-value"},
		Sources: map[string]params.Source{"item": params.SourceDefault},
	}}
	require.True(t, dashboardRun(snapshot).Defaults)

	snapshot.Params.Sources["item"] = params.SourceRequest
	require.False(t, dashboardRun(snapshot).Defaults)

	delete(snapshot.Params.Sources, "item")
	require.False(t, dashboardRun(snapshot).Defaults)
}
