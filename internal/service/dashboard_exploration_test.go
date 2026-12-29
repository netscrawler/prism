package service

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDashboardExploration(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "sales", Source: &dsl.DashboardSource{}},
			{ID: "note", Static: &dsl.DashboardStatic{Kind: "divider"}},
		},
		Items: []dsl.DashboardItem{{Group: &dsl.DashboardGroup{
			ID: "cities", Repeat: "city", Panels: []string{"sales"},
		}}},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "city",
				Type:    "multi",
				Options: []string{"A", "B"},
				Column:  "city",
				Scope:   "group",
				Target:  "cities",
			},
			{
				ID:      "product",
				Type:    "single",
				Options: []string{"X", "Y"},
				Column:  "product",
				Scope:   "dashboard",
			},
			{
				ID:      "other",
				Type:    "single",
				Options: []string{"X"},
				Column:  "city",
				Scope:   "dashboard",
				Exclude: []string{"sales"},
			},
		},
	}
	query := DashboardQuery{
		explore: &DashboardPublication{Version: 2},
		Panels:  []string{"sales"},
		Values: map[string]json.RawMessage{
			"product": []byte(`"X"`),
			"other":   []byte(`"X"`),
		},
		Repeat: &DashboardRepeat{ID: "city", Value: new("B")},
	}

	var policy dashboardPolicy

	require.ErrorIs(t, policy.apply(nil, 3, &doc, &query), models.ErrNotFound)
	require.NoError(t, policy.apply(nil, 2, &doc, &query))

	results := map[string]DashboardPanelResult{
		"sales": {Data: &table.Table{
			Columns: []table.Column{
				{Name: "city", Type: table.String},
				{Name: "product", Type: table.String},
			},
			Rows: [][]any{{"A", "X"}, {"B", "X"}, {"B", "Y"}},
		}},
	}
	result, err := query.selectPanels(t.Context(), time.UTC, doc, results)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"B", "X"}}, result.Panels["sales"].Data.Rows)

	query.Values["city"] = []byte(`["A"]`)
	_, err = query.selectPanels(t.Context(), time.UTC, doc, results)
	require.Error(t, err)

	for _, repeat := range []*DashboardRepeat{nil, {ID: "product", Value: new("X")}, {ID: "city"}} {
		query.Repeat = repeat
		require.Error(t, policy.apply(nil, 2, &doc, &query))
	}

	query.Repeat = nil
	for _, id := range []string{"unknown", "note"} {
		query.Panels = []string{id}
		require.ErrorIs(
			t,
			policy.apply(nil, 2, &doc, &query),
			models.ErrNotFound,
		)
	}
}

func TestPostgresDashboardExplorationLatest(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	id := uuid.New()

	f.exec("delete from dataset_grants")
	f.exec(
		"insert into dashboards(id,owner_id,name,description,draft) values($1,$2,'test','','{}')",
		id,
		accessActor(f.owner),
	)
	f.exec(
		"insert into dashboard_grants(dashboard_id,level) values($1,'view')",
		id,
	)
	f.exec(
		"insert into dashboard_sources(dashboard_id,dataset_id) values($1,$2)",
		id,
		f.root,
	)
	f.exec(
		`insert into dashboard_publications(dashboard_id,version,name,description,definition,dataset_ids,author_id)
		values($1,1,'test','',$2,array[$3::uuid],$4)`,
		id,
		fmt.Sprintf(`{"schema_version":2,
		"nodes":[{"id":"sales","component":"src.dataset","properties":{"dataset_id":%q,"table":"sales"}}],
		"panels":[{"id":"total","source":{"scope":"shared","node":"sales","table":"sales"}}],
		"items":[{"panel":"total"}]}`, f.root),
		f.root,
		accessActor(f.owner),
	)

	m := NewDashboardManager(f.manager.pool, slog.Default(), f.manager, nil)
	f.collector.release <- nil

	result, p, err := m.ExplorePanel(f.viewer, id, 1, "total", DashboardQuery{})
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(2)}}, result.Data.Rows)
	require.ElementsMatch(t, []sqlcgen.ResolveDatasetVersionParams{
		{DatasetID: accessUUID(f.root), Version: 1},
		{DatasetID: accessUUID(f.child), Version: 1},
	}, p.Datasets)

	f.publish(
		f.child,
		2,
		`{"schema_version":2,"nodes":[{"id":"orders","component":"xf.sql","properties":{"sql":"select 1 as id"}}],
		"outputs":[{"node":"orders","table":"orders","columns":[{"name":"id","type":"integer"}]}]}`,
	)
	require.NoError(t, CheckExplorationDashboard(f.viewer, m.q, p))
	f.exec("delete from dataset_connections where dataset_id=$1", f.child)
	require.ErrorIs(
		t,
		CheckExplorationDashboard(f.viewer, m.q, p),
		models.ErrNotFound,
	)
	require.NoError(
		t,
		CheckExplorationDashboard(
			f.viewer,
			m.q,
			DashboardPublication{ID: id, Version: 1},
		),
	)
}
