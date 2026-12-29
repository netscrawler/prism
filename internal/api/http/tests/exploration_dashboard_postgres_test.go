package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/exploration"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationDashboard(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixtureWithSources(
		t,
		4096,
		map[string]collector.SourceFetcher{"src.postgres": &dashboardSources{}},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	viewer, token := f.account(t, auth.RoleViewer)
	user := authClient{bearer: token}
	conn := f.datasetConnection(t, ownerID)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[`+datasetSource+`,{"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select id, 11 as total from orders union all select id, 22 as total from orders"}}],
 "panels":[{"id":"sales","source":{"scope":"shared","node":"sales","table":"sales"}}],
 "items":[{"group":{"id":"g","repeat":"region","panels":["sales"]}}],
 "variables":[{"id":"region","type":"single","scope":"dashboard","column":"id","options":["1","2"]}]}}`,
	)
	id := path.Base(url)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	var call explorationCall = newAuthCallWithServices(t, f.pool, nil, f.datasets, nil)

	session, execute := call.open(t, user)
	input := fmt.Sprintf(
		`{"kind":"dashboard","dashboard_id":%q,"version":1,"panel_id":"sales","filters":{"region":"1"},"repeat":{"id":"region","value":"1"}}`,
		id,
	)
	execute(input, 404)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'view')`,
		id,
		viewer,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		`update exploration_limits set limits=limits || '{"rows":1}'`,
	)
	require.NoError(t, err)

	for _, bad := range []string{`"table":null`, `"rows":[]`, `"exploration_id":null`} {
		execute(strings.Replace(input, "{", "{"+bad+",", 1), 400)
	}

	execute(strings.Replace(input, `"version":1`, `"version":2`, 1), 404)
	execute(
		strings.Replace(input, `"filters":{"region":"1"}`, `"filters":null`, 1),
		400,
	)

	var result exploration.Result

	require.NoError(t, json.Unmarshal([]byte(execute(input, 200)), &result))
	require.Len(t, result.Rows, 1)

	sql := fmt.Sprintf(
		`{"kind":"duckdb","sql":"select id from %s"}`,
		result.Name,
	)
	require.Contains(
		t,
		call(user, http.MethodPost, session+"/sql", sql, 200).Body.String(),
		`"rows":[[1]]`,
	)

	const history = "/api/v1/exploration-history"

	list := func() []exploration.Execution {
		t.Helper()

		rec := call(user, http.MethodGet, history, "", 200)

		var entries []exploration.Execution

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &entries))
		require.GreaterOrEqual(t, len(entries), 2)

		return entries[:2]
	}
	entries := list()
	panel := entries[1]
	require.Equal(t, id, panel.DashboardID.String())
	require.Equal(t, "sales", panel.PanelID)
	require.Equal(t, "1", *panel.Repeat.Value)
	require.JSONEq(t, `"1"`, string(panel.Filters["region"]))

	for _, entry := range entries {
		require.True(t, entry.Available)
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			200,
		)
	}

	_, err = f.pool.Exec(t.Context(), "delete from dashboard_sources")
	require.NoError(t, err)

	for _, entry := range list() {
		require.False(t, entry.Available)
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			404,
		)
	}

	call(user, http.MethodPost, session+"/sql", sql, 404)
	execute(input, 404)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)
	execute(input, 200)

	_, err = f.pool.Exec(t.Context(), "delete from dashboard_grants")
	require.NoError(t, err)
	execute(input, 404)
	call(user, http.MethodPost, session+"/sql", sql, 404)

	for _, entry := range entries {
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			404,
		)
	}
}
