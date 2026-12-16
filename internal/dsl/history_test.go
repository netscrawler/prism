package dsl_test

import (
	"strings"
	"testing"

	"support_bot/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDashboardHistoryDefaultsAndBounds(t *testing.T) {
	t.Parallel()

	report := strings.TrimSuffix(
		string(reportDocument(sourceNode, sinkNode("orders", "orders"))),
		"}",
	)
	for _, tt := range []struct {
		name        string
		history     string
		want        dsl.History
		fieldErrors []string
	}{
		{
			name: "absent",
			want: dsl.History{Days: 90, MaxVersions: 200},
		},
		{
			name:    "empty",
			history: `,"history":{}`,
			want:    dsl.History{Days: 90, MaxVersions: 200},
		},
		{
			name:    "days only",
			history: `,"history":{"days":1}`,
			want:    dsl.History{Days: 1, MaxVersions: 200},
		},
		{
			name:    "versions only",
			history: `,"history":{"max_versions":1}`,
			want:    dsl.History{Days: 90, MaxVersions: 1},
		},
		{
			name:    "upper bounds",
			history: `,"history":{"days":3650,"max_versions":10000}`,
			want:    dsl.History{Days: 3650, MaxVersions: 10000},
		},
		{
			name:        "below bounds",
			history:     `,"history":{"days":0,"max_versions":0}`,
			fieldErrors: []string{"/history/days invalid_schema", "/history/max_versions invalid_schema"},
		},
		{
			name:        "above bounds",
			history:     `,"history":{"days":3651,"max_versions":10001}`,
			fieldErrors: []string{"/history/days invalid_schema", "/history/max_versions invalid_schema"},
		},
		{
			name:        "unknown field",
			history:     `,"history":{"limit":5}`,
			fieldErrors: []string{"/history/limit unknown_field"},
		},
		{
			name:        "null object",
			history:     `,"history":null`,
			fieldErrors: []string{"/history invalid_type"},
		},
		{
			name:        "fractional days",
			history:     `,"history":{"days":1.5}`,
			fieldErrors: []string{"/history/days invalid_type"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw := []byte(report + tt.history + "}")
			validation := dsl.Validate(raw, dsl.ValidationContext{})

			if len(tt.fieldErrors) > 0 {
				require.False(t, validation.Valid)
				require.Equal(t, tt.fieldErrors, fieldKeys(validation.Fields))

				return
			}

			require.True(t, validation.Valid, "%+v", validation.Fields)

			parsed, err := dsl.Parse(raw)
			require.NoError(t, err)
			require.Equal(t, tt.want, parsed.History)
		})
	}
}
