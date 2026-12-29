package dsl_test

import (
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDashboardActions(t *testing.T) {
	t.Parallel()

	const (
		chart = `"visualization":{"kind":"combo","x":"city","series":[{"field":"total","as":"bar"}]},`
		doc   = `"target":"00000000-0000-4000-8000-000000000001"`
	)

	validate := func(view, rules string) dsl.ValidationResult {
		raw := `{"schema_version":2,"nodes":[` + sourceNode + `],"panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"},` + view + `"actions":[` + rules + `]}],"items":[{"panel":"a"}],"tabs":[{"id":"next"}],"variables":[{"id":"city","type":"text","column":"city","scope":"dashboard"}]}`
		_, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})

		return result
	}

	for _, rules := range []string{
		`{"kind":"tab","target":"next"},{"kind":"details","series":"total"}`,
		`{"kind":"filter","params":{"city":"x"}}`,
		`{"kind":"dashboard",` + doc + `,"params":{"amount":"y","city":"x"}}`,
		`{"kind":"url","url":"https://example.org/details"}`,
	} {
		result := validate(chart, rules)
		require.True(t, result.Valid, "%+v", result.Fields)
	}

	result := validate(
		"",
		`{"kind":"report","column":"city",`+doc+`,"params":{"id":"total"}},{"kind":"explore","column":"total"}`,
	)
	require.True(t, result.Valid, "%+v", result.Fields)

	for _, rules := range []string{
		`{"kind":"tab","target":"unknown"}`,
		`{"kind":"filter","params":{"unknown":"x"}}`,
		`{"kind":"filter","params":{"city":"id"}}`,
		`{"kind":"dashboard","target":"../login","params":{"city":"x"}}`,
		`{"kind":"report",` + doc + `}`,
		`{"kind":"details","series":"city"}`,
		`{"kind":"details","series":"total","column":"total"}`,
		`{"kind":"details"},{"kind":"explore"}`,
		`{"kind":"details","url":"https://example.org"}`,
		`{"kind":"url","url":"javascript:alert(1)"}`,
		`{"kind":"url","url":"https://me:password@example.org"}`,
	} {
		result := validate(chart, rules)
		require.NotEmpty(t, result.Fields, rules)
		require.Contains(t, result.Fields[0].Path, "/panels/0/actions/")
	}

	require.False(t, validate("", `{"kind":"details"}`).Valid)
	require.False(
		t,
		validate(
			`"visualization":{"kind":"stat","y":"total"},`,
			`{"kind":"details"}`,
		).Valid,
	)
}
