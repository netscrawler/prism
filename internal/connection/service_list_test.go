package connection

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceListFiltersBeforePaginatingConfig(t *testing.T) {
	t.Parallel()

	source := &Source{config: staticProvider([]Entry{
		{Kind: Grafana, Name: "Европа", Config: GrafanaConfig{}},
		{Kind: HTTP, Name: "Европа-2", Config: HTTPConfig{}},
		{Kind: HTTP, Name: "Европа-1", Config: HTTPConfig{}},
		{Kind: HTTP, Name: "Азия", Config: HTTPConfig{}},
	})}
	service := NewService(source, nil, nil)
	filter := ListFilter{Kind: HTTP, Query: "еВрОпА", Limit: 1, Offset: 1}

	page, total, err := service.List(t.Context(), filter)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, page, 1)
	require.Equal(t, "Европа-2", page[0].Name)
	require.Equal(t, ConfigMode, page[0].Source)
	require.Equal(t, configConnectionID(connectionKey{
		kind: HTTP,
		name: "Европа-2",
	}), page[0].ID)

	filter.Offset = math.MaxInt

	page, total, err = service.List(t.Context(), filter)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Empty(t, page)
}
