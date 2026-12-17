package dsl_test

import (
	"strings"
	"testing"

	"support_bot/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDashboardLiveDefaultsAndBounds(t *testing.T) {
	t.Parallel()

	report := strings.TrimSuffix(
		string(reportDocument(sourceNode, sinkNode("orders", "orders"))),
		"}",
	)
	for _, tt := range []struct {
		name  string
		live  string
		want  dsl.Live
		issue string
	}{
		{name: "absent", want: dsl.Live{CacheTTLMinutes: 10}},
		{name: "empty", live: `,"live":{}`, want: dsl.Live{CacheTTLMinutes: 10}},
		{
			name: "enabled",
			live: `,"live":{"enabled":true}`,
			want: dsl.Live{Enabled: true, CacheTTLMinutes: 10},
		},
		{
			name: "minimum TTL",
			live: `,"live":{"cache_ttl_minutes":1}`,
			want: dsl.Live{CacheTTLMinutes: 1},
		},
		{
			name: "maximum TTL",
			live: `,"live":{"cache_ttl_minutes":1440}`,
			want: dsl.Live{CacheTTLMinutes: 1440},
		},
		{
			name:  "below minimum",
			live:  `,"live":{"cache_ttl_minutes":0}`,
			issue: "/live/cache_ttl_minutes invalid_schema",
		},
		{
			name:  "above maximum",
			live:  `,"live":{"cache_ttl_minutes":1441}`,
			issue: "/live/cache_ttl_minutes invalid_schema",
		},
		{
			name:  "unknown field",
			live:  `,"live":{"enable":true}`,
			issue: "/live/enable unknown_field",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw := []byte(report + tt.live + "}")
			validation := dsl.Validate(raw, dsl.ValidationContext{})

			if tt.issue != "" {
				require.False(t, validation.Valid)
				require.Equal(
					t,
					[]string{tt.issue},
					fieldKeys(validation.Fields),
				)

				return
			}

			require.True(t, validation.Valid, "%+v", validation.Fields)

			parsed, err := dsl.Parse(raw)
			require.NoError(t, err)
			require.Equal(t, tt.want, parsed.Live)
		})
	}
}
