package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"testing"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardVariables(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(
		t,
		4096,
		map[string]collector.SourceFetcher{"src.postgres": sources},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	ds, tag := f.publishedDataset(t, owner, conn)
	ctx, url := f.dashboardViewer(
		t,
		owner,
		fmt.Sprintf(`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[%s,{"id":"stores","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}}],
 "panels":[{"id":"city","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"all","source":{"scope":"shared","node":"orders","table":"orders"}}],
 "items":[{"panel":"city"},{"panel":"all"}],
 "variables":[
 {"id":"store","type":"single","scope":"dashboard","column":"id","depends_on":{"city":"id"},
 "source":{"scope":"shared","node":"stores","table":"stores"},"option_column":"id"},
 {"id":"city","type":"single","scope":"dashboard","column":"id","depends_on":{"country":"id"},
 "source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"id"},
 {"id":"country","type":"single","scope":"dashboard","column":"id","exclude":["all"],"options":["1","2"]}]}}`, datasetSource, path.Base(ds)),
	)
	id := uuid.MustParse(path.Base(url))
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	var query service.DashboardQuery

	denied, err := f.dashboards.ExecuteFiltered(ctx, id, query)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Nil(t, denied)
	require.Zero(t, sources.postgres.Load())
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/datasets/"+path.Base(ds),
		"",
		tag,
		204,
	)

	query.Values = map[string]json.RawMessage{
		"country": []byte(`"1"`),
		"city":    []byte(`"1"`),
	}

	got, err := f.dashboards.ExecuteFiltered(ctx, id, query)
	require.NoError(t, err)
	require.EqualValues(t, 2, sources.postgres.Load())
	require.Equal(
		t,
		map[string][]string{
			"country": {"1", "2"},
			"city":    {"1"},
			"store":   {"1"},
		},
		got.Options,
	)
	require.Len(t, got.Panels, 2)
	require.Len(t, got.Panels["city"].Data.Rows, 1)

	options, err := f.dashboards.ExecuteFiltered(
		ctx,
		id,
		service.DashboardQuery{
			Panels: []string{}, OptionsOnly: true, Values: query.Values,
		},
	)
	require.NoError(t, err)
	require.Empty(t, options.Panels)
	require.Equal(t, got.Options, options.Options)

	query.Values["country"] = []byte(`"2"`)
	delete(query.Values, "city")

	got, err = f.dashboards.ExecuteFiltered(ctx, id, query)
	require.NoError(t, err)
	require.Empty(t, got.Options["city"])
	require.Empty(t, got.Panels["city"].Data.Rows)
	require.Len(t, got.Panels["all"].Data.Rows, 1)

	f.call(t, owner, http.MethodDelete, ds+"/connections/"+conn, "", "", 204)

	denied, err = f.dashboards.ExecuteFiltered(ctx, id, query)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Nil(t, denied)
}

func TestPostgresDashboardPreview(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)

	const body = `{"name":"Sales %[1]s","definition":{"schema_version":2,"panels":[{"id":"%[1]s"}],
 "tabs":[{"id":"%[1]s","items":[{"group":{"id":"%[1]s","collapsed":true,"panels":["%[1]s"]}}]}],
 "variables":[{"id":"region","type":"single","scope":"dashboard","column":"id","options":["%[1]s"]}]}}`

	created := f.call(
		t,
		owner,
		http.MethodPost,
		dashboardList,
		fmt.Sprintf(body, "public"),
		"",
		201,
	)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	run := func(suffix string, status int) string {
		t.Helper()

		return f.call(
			t,
			owner,
			http.MethodPost,
			url+suffix,
			`{"values":{}}`,
			"",
			status,
		).Body.String()
	}
	run("/view", 404)
	require.Contains(t, run("/preview", 200), "public")

	tag = f.call(t, owner, http.MethodPost, url+"/publish", "", tag, 204).
		Header().
		Get(httplib.HeaderETag)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/draft",
		fmt.Sprintf(body, "private"),
		tag,
		204,
	)

	for suffix, want := range map[string]string{"/view": "public", "/preview": "private"} {
		version := ""
		if suffix == "/view" {
			version = `"version":1,"allow_export":true,`
		}

		require.JSONEq(
			t,
			fmt.Sprintf(
				`{`+version+`"name":"Sales %[1]s","items":[],"tabs":[{"id":"%[1]s","items":[{"group":{"id":"%[1]s","collapsed":true,"panels":["%[1]s"]}}]}],
 "panels":{"%[1]s":{}},"options":{"region":["%[1]s"]},"option_warnings":{}}`,
				want,
			),
			run(suffix, 200),
		)
	}
}
