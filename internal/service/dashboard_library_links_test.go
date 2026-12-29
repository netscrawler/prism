package service

import (
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestLinkedSharedSources(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"nodes":[
 {"id":"a","component":"src.postgres","connection":"pg","properties":{"query":"select 1"}},
 {"id":"b","component":"src.postgres","connection":"pg","properties":{"query":"select 2"}}],
 "panels":[
 {"id":"first","source":{"scope":"shared","node":"a","table":"a"},"library":{"id":"a1234567-0000-4000-8000-000000000001","version":1}},
 {"id":"second","source":{"scope":"shared","node":"b","table":"b"},"library":{"id":"a1234567-0000-4000-8000-000000000001","version":1}}],
 "items":[{"panel":"first"},{"panel":"second"}]}`

	doc, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, result.Fields)

	link := *doc.Panels[0].Library
	link.Version++

	panel := dsl.DashboardPanel{
		Title:         "Новый заголовок",
		Visualization: &dsl.DashboardVisualization{Kind: "table"},
	}
	updated, err := (panelChange{link: link, template: panel, size: 1}).replace(
		doc,
		"",
		"",
	)
	require.NoError(t, err)

	doc, result = dsl.ValidateDashboard(updated, dsl.ValidationContext{})
	require.True(t, result.Valid, result.Fields)
	require.Equal(t, "a", doc.Panels[0].Source.Node)
	require.Equal(t, "b", doc.Panels[1].Source.Node)

	for _, p := range doc.Panels {
		require.Equal(t, panel.Title, p.Title)
		require.Equal(t, panel.Visualization, p.Visualization)
		require.Equal(t, link, *p.Library)
	}

	panel.Source = &dsl.DashboardSource{Scope: "local", Node: "a", Table: "a"}
	_, err = (panelChange{link: link, template: panel, size: 1}).replace(
		doc,
		"",
		"",
	)
	require.Error(t, err)
}

func TestLinkedStaticPanel(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"panels":[{"id":"a","static":{"kind":"divider"},"library":{"id":"a1234567-0000-4000-8000-000000000001","version":1}}],"items":[{"panel":"a"}]}`

	doc, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, result.Fields)

	before, err := panelContent(doc.Panels[0])
	require.NoError(t, err)

	link := *doc.Panels[0].Library
	link.Version++

	panel := dsl.DashboardPanel{
		Static: &dsl.DashboardStatic{Kind: "text", Content: "Hello"},
	}
	updated, err := (panelChange{link: link, template: panel, size: 1}).replace(
		doc,
		"",
		"",
	)
	require.NoError(t, err)

	doc, result = dsl.ValidateDashboard(updated, dsl.ValidationContext{})
	require.True(t, result.Valid, result.Fields)
	require.Equal(t, panel.Static, doc.Panels[0].Static)

	after, err := panelContent(doc.Panels[0])
	require.NoError(t, err)
	require.NotEqual(t, before, after)
}
