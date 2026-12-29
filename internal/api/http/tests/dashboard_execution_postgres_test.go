package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type dashboardSources struct {
	postgres, jira, local atomic.Int32
	failShared            atomic.Bool
	started, release      chan struct{}
}

func (s *dashboardSources) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	if req.CardUUID != "" {
		s.jira.Add(1)

		return nil, errors.New("SECRET: Jira unavailable")
	}

	if strings.Contains(req.Query, "as country") {
		return &table.Table{
			Columns: []table.Column{
				{Name: "lon", Type: table.Integer},
				{Name: "lat", Type: table.Integer},
				{Name: "country", Type: table.String},
			},
			Rows: [][]any{{int64(37), int64(55), "ru"}},
		}, nil
	}

	if strings.Contains(req.Query, "as started") {
		return &table.Table{
			Columns: []table.Column{
				{Name: "started", Type: table.DateTime},
				{Name: "finished", Type: table.DateTime},
				{Name: "task", Type: table.String},
				{Name: "status", Type: table.String},
			},
			Rows: [][]any{
				{
					time.Unix(0, 0).UTC(),
					time.Unix(3600, 0).UTC(),
					"API",
					"Проверка",
				},
			},
		}, nil
	}

	if strings.Contains(req.Query, "2 as dest") {
		return &table.Table{
			Columns: []table.Column{
				{Name: "id", Type: table.Integer},
				{Name: "dest", Type: table.Integer},
			},
			Rows: [][]any{{int64(1), int64(2)}},
		}, nil
	}

	if strings.Contains(req.Query, "select 3") {
		s.local.Add(1)

		return dashboardRow(3), nil
	}

	if s.postgres.Add(1) == 1 && s.started != nil {
		close(s.started)

		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	if s.failShared.Load() {
		return nil, errors.New("SECRET: Sales unavailable")
	}

	if strings.Contains(req.Query, "select 2") {
		return dashboardRow(2), nil
	}

	return dashboardRow(1), nil
}

func dashboardRow(id int64) *table.Table {
	return &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
		Rows:    [][]any{{id}},
	}
}

func (f scriptHTTPFixture) dashboardViewer(
	t *testing.T,
	owner, body string,
) (context.Context, string) {
	t.Helper()

	viewer, _ := f.account(t, auth.RoleViewer)
	created := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := created.Header().Get(httplib.Location)
	f.call(
		t,
		owner,
		http.MethodPost,
		url+"/publish",
		"",
		created.Header().Get(httplib.HeaderETag),
		204,
	)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'view')`,
		path.Base(url),
		viewer,
	)
	require.NoError(t, err)

	return auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: viewer, Role: auth.RoleViewer},
	), url
}

func TestPostgresDashboardExecution(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(
		t,
		4096,
		map[string]collector.SourceFetcher{
			"src.postgres": sources,
			"src.jira":     sources,
		},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	pg := f.datasetConnection(t, ownerID)
	jira := uuid.NewString()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login,revision)
 values($1,'issues','jira','{}',$2,'owner',1)`,
		jira,
		ownerID,
	)
	require.NoError(t, err)

	panels := [13]string{
		`{"id":"static"}`,
		`{"id":"local","nodes":[{"id":"orders","component":"src.postgres","connection":"pg","properties":{"query":"select 3 as id"}},
 {"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select id + 20 as total from orders"}}],
 "source":{"scope":"local","node":"sales","table":"sales"}}`,
		`{"id":"jira","nodes":[{"id":"orders","component":"src.jira","connection":"issues","properties":{"card_uuid":"project=SECRET"}}],
 "source":{"scope":"local","node":"orders","table":"orders"}}`,
	}
	items := [13]string{
		`{"panel":"static"}`,
		`{"panel":"jira"}`,
		`{"panel":"local"}`,
	}

	for i := range 10 {
		panels[i+3] = fmt.Sprintf(
			`{"id":"p%d","source":{"scope":"shared","node":"sales","table":"sales"}}`,
			i,
		)
		items[i+3] = fmt.Sprintf(`{"panel":"p%d"}`, i)
	}

	ctx, url := f.dashboardViewer(
		t,
		owner,
		fmt.Sprintf(`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[%s,{"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select id + 10 as total from orders"}}],
 "panels":[%s],"items":[%s]}}`, datasetSource, strings.Join(panels[:], ","), strings.Join(items[:], ",")),
	)
	id := uuid.MustParse(path.Base(url))
	denied, err := f.dashboards.Execute(ctx, id)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Nil(t, denied)
	require.Zero(t, sources.local.Load())
	require.Zero(t, sources.postgres.Load())
	require.Zero(t, sources.jira.Load())

	for _, conn := range []string{pg, jira} {
		f.call(
			t,
			owner,
			http.MethodPut,
			url+"/connections/"+conn,
			"",
			httplib.ETag("connection", conn, 1),
			204,
		)
	}

	got, err := f.dashboards.Execute(ctx, id)
	require.NoError(t, err)
	require.Len(t, got, len(panels))
	require.EqualValues(t, 1, sources.postgres.Load())
	require.EqualValues(t, 1, sources.jira.Load())
	require.EqualValues(t, 1, sources.local.Load())
	require.Zero(t, got["static"])
	require.NotNil(t, got["local"].Data)
	require.Equal(t, [][]any{{int64(23)}}, got["local"].Data.Rows)
	require.NotEmpty(t, got["jira"].Error)
	require.NotContains(t, got["jira"].Error, "SECRET")
	require.Nil(t, got["jira"].Data)

	for i := range 10 {
		result := got[fmt.Sprintf("p%d", i)]
		require.Empty(t, result.Error)
		require.Same(t, got["p0"].Data, result.Data)
	}

	require.NotNil(t, got["p0"].Data)
	require.Equal(t, [][]any{{int64(11)}}, got["p0"].Data.Rows)

	sources.failShared.Store(true)

	got, err = f.dashboards.Execute(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, got["local"].Data)
	require.Equal(t, [][]any{{int64(23)}}, got["local"].Data.Rows)

	for i := range 10 {
		result := got[fmt.Sprintf("p%d", i)]
		require.NotEmpty(t, result.Error)
		require.NotContains(t, result.Error, "SECRET")
		require.Nil(t, result.Data)
	}
}

func TestPostgresDashboardLayout(t *testing.T) {
	t.Parallel()

	const body = `{"name":"Sales","definition":{"schema_version":2,
 "panels":[{"id":"a","repeat":"region","layout":{"x":0,"y":0,"w":12,"h":3}},
 {"id":"b","responsive":{"phone":{"hidden":true,"order":0}}}],
 "items":[{"panel":"a"},{"group":{"id":"g","repeat":"region","panels":["b"]}}],
 "variables":[{"id":"region","type":"single","scope":"dashboard","column":"id","options":["1","2"]}]}}`

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	_, url := f.dashboardViewer(t, owner, body)
	draft := f.call(t, owner, http.MethodGet, url+"/draft", "", "", 200)
	validateOpenAPIResponse(t, "GET "+dashboardList+"/{id}/draft", draft)

	saved := f.call(
		t,
		owner,
		http.MethodPut,
		url+"/draft",
		strings.NewReplacer(
			`"h":3`, `"h":6`,
			`"repeat":"region",`, "",
			`"order":0`, `"order":1`,
		).Replace(body),
		draft.Header().Get(httplib.HeaderETag),
		204,
	)

	view := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/view",
		`{"panels":[]}`,
		"",
		200,
	)
	validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}/view", view)

	var published, preview service.DashboardResult

	require.NoError(t, json.Unmarshal(view.Body.Bytes(), &published))
	require.Empty(t, published.Panels)
	require.Equal(t, map[string]string{"a": "region"}, published.Repeat)
	require.Equal(t, "region", published.Items[1].Group.Repeat)
	require.Equal(
		t,
		dsl.DashboardDeviceLayout{Hidden: new(true), Order: new(0)},
		published.Responsive["b"]["phone"],
	)
	require.Equal(
		t,
		map[string]dsl.DashboardLayout{"a": {W: 12, H: 3}},
		published.Layout,
	)

	f.call(
		t,
		owner,
		http.MethodPost,
		url+"/view",
		`{"panels":["a"],"repeat":{"id":"region","value":"1"}}`,
		"",
		200,
	)

	for _, body := range []string{
		`{"panels":["a"],"repeat":{"id":"region","value":"3"}}`,
		`{"panels":["a"],"repeat":{"id":"region","value":"1"},"values":{"region":"2"}}`,
		`{"panels":[],"repeat":{"id":"region","value":"1"}}`,
	} {
		f.call(t, owner, http.MethodPost, url+"/view", body, "", 422)
	}

	rec := f.call(t, owner, http.MethodPost, url+"/preview", "{}", "", 200)
	validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}/preview", rec)
	require.NotEmpty(t, rec.Header().Get(httplib.HeaderETag))
	require.Equal(
		t,
		saved.Header().Get(httplib.HeaderETag),
		rec.Header().Get(httplib.HeaderETag),
	)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &preview))
	require.Empty(t, preview.Repeat)
	require.Empty(t, preview.Items[1].Group.Repeat)
	require.Equal(
		t,
		dsl.DashboardDeviceLayout{Hidden: new(true), Order: new(1)},
		preview.Responsive["b"]["phone"],
	)
	require.Equal(
		t,
		map[string]dsl.DashboardLayout{"a": {W: 12, H: 6}},
		preview.Layout,
	)
}

func TestPostgresDashboardRefresh(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(t, 4096,
		map[string]collector.SourceFetcher{"src.postgres": sources})
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[`+datasetSource+`],
 "panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"b","repeat":"store","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"c","nodes":[{"id":"other","component":"src.postgres","connection":"pg","properties":{"query":"select 3 as id"}}],
 "source":{"scope":"local","node":"other","table":"other"}}],
 "items":[{"panel":"a"},{"panel":"b"},{"panel":"c"}],
 "variables":[{"id":"store","type":"single","scope":"panel","target":"b","column":"id","depends_on":{"region":"id"},
 "source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"id"},
 {"id":"region","type":"single","scope":"dashboard","column":"id","exclude":["c"],"options":["1","2"]}]}}`,
	)
	view := func(body string, status int) service.DashboardResult {
		t.Helper()

		rec := f.call(t, owner, http.MethodPost, url+"/view", body, "", status)

		var result service.DashboardResult

		if status == http.StatusOK {
			validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}/view", rec)
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		}

		return result
	}

	const selected = `{"panels":["a","b"],"values":{"region":"2"}}`

	view(selected, 403)
	f.call(t, owner, http.MethodPut, url+"/connections/"+conn, "",
		httplib.ETag("connection", conn, 1), 204)

	layout := view(`{"panels":[]}`, 200)
	require.EqualValues(t, 1, layout.Version)
	require.Equal(t, "Sales", layout.Name)
	require.Len(t, layout.Items, 3)
	require.Empty(t, layout.Panels)
	require.Equal(t, "store", layout.Repeat["b"])
	require.Empty(t, layout.Options)
	require.Equal(t, []service.DashboardFilterField{
		{
			ID:        "store",
			Type:      "single",
			Scope:     "panel",
			Target:    "b",
			DependsOn: []string{"region"},
		},
		{
			ID:      "region",
			Type:    "single",
			Scope:   "dashboard",
			Exclude: []string{"c"},
		},
	}, layout.Filters)
	view(`{"options_only":true}`, 422)
	view(`{"panels":["a"],"options_only":true}`, 422)
	view(`{"panels":["a","unknown"]}`, 422)
	f.call(t, owner, http.MethodPost, url+"/preview", selected, "", 400)
	require.Zero(t, sources.postgres.Load())

	got := view(selected, 200)
	require.Equal(t, layout.Version, got.Version)
	require.Len(t, got.Panels, 2)

	for _, id := range []string{"a", "b"} {
		require.NotNil(t, got.Panels[id].Data)
		require.Empty(t, got.Panels[id].Data.Rows)
	}

	require.Empty(t, got.Options["store"])
	require.EqualValues(t, 1, sources.postgres.Load())
	require.Zero(t, sources.local.Load())

	options := view(
		`{"panels":[],"options_only":true,"values":{"region":"1"}}`,
		200,
	)
	require.Equal(t, layout.Version, options.Version)
	require.Empty(t, options.Panels)
	require.Equal(
		t,
		map[string][]string{"region": {"1", "2"}, "store": {"1"}},
		options.Options,
	)
	require.EqualValues(t, 2, sources.postgres.Load())
	require.Zero(t, sources.local.Load())
	view(
		`{"panels":[],"options_only":true,"values":{"region":"2","store":"1"}}`,
		422,
	)
}

func TestPostgresDashboardExecutionDatasets(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(
		t,
		1024,
		map[string]collector.SourceFetcher{"src.postgres": sources},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	ds, tag := f.publishedDataset(t, owner, conn)
	v2 := strings.Replace(initialDataset, "select 1", "select 2", 1)
	saved := f.call(t, owner, http.MethodPut, ds+"/draft", v2, tag, 204)
	pub := f.call(
		t,
		owner,
		http.MethodPost,
		ds+"/publish",
		"",
		saved.Header().Get(httplib.HeaderETag),
		200,
	)
	ctx, url := f.dashboardViewer(
		t,
		owner,
		fmt.Sprintf(`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[{"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders"}}],
 "panels":[{"id":"latest","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"pinned","source":{"scope":"local","node":"orders","table":"orders"},"nodes":[
 {"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders","version":1}}]}],
 "items":[{"panel":"latest"},{"panel":"pinned"}]}}`, path.Base(ds)),
	)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/datasets/"+path.Base(ds),
		"",
		pub.Header().Get(httplib.HeaderETag),
		204,
	)

	id := uuid.MustParse(path.Base(url))
	got, err := f.dashboards.Execute(ctx, id)
	require.NoError(t, err)

	for panel, want := range map[string]int64{"latest": 2, "pinned": 1} {
		require.Empty(t, got[panel].Error)
		require.NotNil(t, got[panel].Data)
		require.Equal(t, [][]any{{want}}, got[panel].Data.Rows)
	}

	f.call(t, owner, http.MethodDelete, ds+"/connections/"+conn, "", "", 204)

	before := sources.postgres.Load()
	denied, err := f.dashboards.Execute(ctx, id)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Nil(t, denied)
	require.Equal(t, before, sources.postgres.Load())
}

func TestPostgresDashboardExecutionRevoked(t *testing.T) {
	t.Parallel()
	checkDashboardRevoked(t, false, service.DashboardQuery{})
}

func TestPostgresDashboardOptionsRevoked(t *testing.T) {
	t.Parallel()
	checkDashboardRevoked(
		t,
		false,
		service.DashboardQuery{Panels: []string{}, OptionsOnly: true},
	)
}

func TestPostgresDashboardPreviewRevoked(t *testing.T) {
	t.Parallel()
	checkDashboardRevoked(t, true, service.DashboardQuery{})
}

func checkDashboardRevoked(
	t *testing.T,
	preview bool,
	query service.DashboardQuery,
) {
	t.Helper()

	sources := &dashboardSources{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	f := newScriptHTTPFixtureWithSources(
		t,
		1024,
		map[string]collector.SourceFetcher{"src.postgres": sources},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	ctx, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,"nodes":[`+datasetSource+`],
 "panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"}}],"items":[{"panel":"a"}],
 "variables":[{"id":"city","type":"single","scope":"dashboard","column":"id",
 "source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"id"}]}}`,
	)
	grant := url + "/connections/" + conn
	f.call(
		t,
		owner,
		http.MethodPut,
		grant,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	execute := f.dashboards.ExecuteFiltered

	var editor uuid.UUID

	if preview {
		editor, _ = f.account(t, auth.RoleEditor)

		_, err := f.pool.Exec(
			ctx,
			"insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'edit')",
			path.Base(url),
			editor,
		)
		require.NoError(t, err)

		ctx = auth.WithPrincipal(
			t.Context(),
			auth.Principal{AccountID: editor, Role: auth.RoleEditor},
		)
		execute = f.dashboards.Preview
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)

	defer cancel()

	id := uuid.MustParse(path.Base(url))
	done := make(chan struct{})

	var (
		got *service.DashboardResult
		err error
	)

	go func() {
		defer close(done)

		got, err = execute(ctx, id, query)
	}()

	select {
	case <-sources.started:
	case <-done:
		t.Fatalf("execution stopped before source request: %v, %v", got, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if preview {
		_, updateErr := f.pool.Exec(
			ctx,
			"update dashboard_grants set level='view' where dashboard_id=$1 and account_id=$2",
			id,
			editor,
		)
		require.NoError(t, updateErr)
	} else {
		f.call(t, owner, http.MethodDelete, grant, "", "", 204)
	}

	close(sources.release)
	<-done
	require.NoError(t, ctx.Err())
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Nil(t, got)
}

func TestPostgresDashboardNonFinitePanel(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixtureWithSources(
		t,
		4096,
		map[string]collector.SourceFetcher{"src.postgres": &dashboardSources{}},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[`+datasetSource+`,{"id":"bad","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select 'NaN'::double as amount from orders"}}],
 "panels":[{"id":"ok","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"bad","source":{"scope":"shared","node":"bad","table":"bad"}}],"items":[{"panel":"ok"},{"panel":"bad"}]}}`,
	)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	rec := f.call(t, owner, http.MethodPost, url+"/view", "{}", "", 200)
	validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}/view", rec)
	require.Contains(t, rec.Body.String(), `"rows":[[1]]`)
	require.Contains(t, rec.Body.String(), `"bad":{"error":`)
	require.NotContains(t, rec.Body.String(), "NaN")
}

func TestPostgresDashboardVisualization(t *testing.T) {
	t.Parallel()

	body := `{"name":"Sales","definition":{"schema_version":2,
 "nodes":[` + strings.Replace(datasetSource, "1 as id", "1 as id, 2 as dest", 1) + `],
 "panels":[{"id":"sales","source":{"scope":"shared","node":"orders","table":"orders"}}],
 "items":[{"panel":"sales"}]}}`

	f := newScriptHTTPFixtureWithSources(t, 4096,
		map[string]collector.SourceFetcher{"src.postgres": &dashboardSources{}})
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	conn := f.datasetConnection(t, ownerID)
	created := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	grants := fmt.Sprintf(
		`{"owner_id":%q,"everyone":"view","users":[],"groups":[]}`,
		ownerID,
	)

	tag = f.call(t, owner, http.MethodPut, url+"/access", grants, tag, 204).
		Header().
		Get(httplib.HeaderETag)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	tag = f.call(t, owner, http.MethodPost, url+"/publish", "", tag, 204).
		Header().
		Get(httplib.HeaderETag)

	save := func(settings string) {
		t.Helper()

		draft := strings.Replace(
			body,
			`"source":`,
			`"visualization":{`+settings+`},"source":`,
			1,
		)

		tag = f.call(t, owner, http.MethodPut, url+"/draft", draft, tag, 204).
			Header().Get(httplib.HeaderETag)
	}
	save(`"kind":"line","x":"id","y":"id"`)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)

	check := func(token, suffix, version, expected string) {
		t.Helper()

		rec := f.call(t, token, http.MethodPost, url+suffix, "{}", "", 200)
		validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}"+suffix, rec)
		require.JSONEq(
			t,
			`{`+version+`"name":"Sales","items":[{"panel":"sales"}],"tabs":[],"panels":{"sales":{"data":{"columns":[{"name":"id","type":"integer"},{"name":"dest","type":"integer"}],"rows":[[1,2]]},
 "visualization":`+expected+`}},"options":{},"option_warnings":{}}`,
			rec.Body.String(),
		)
	}
	check(
		viewer,
		"/view",
		`"version":1,`,
		`{"kind":"table","columns":["id","dest"],"rows":[["1","2"]]}`,
	)
	check(
		owner,
		"/preview",
		"",
		`{"kind":"line","label":"id","points":[{"x":"1","position":0,"y":1}]}`,
	)

	for _, kind := range []string{"stat", "kpi", "sparkline", "bar_gauge", "gauge"} {
		settings := `"kind":"` + kind + `","y":"id","warning":0,"critical":1`

		save(settings)

		extra := ""

		switch kind {
		case "gauge", "bar_gauge":
			extra = `,"min":0,"max":100`
		case "sparkline":
			extra = `,"values":[1]`
		}

		expected := `{"kind":"` + kind + `","label":"id","value":1,"warning":0,"critical":1` + extra + `}`
		check(owner, "/preview", "", expected)
	}

	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(
		viewer,
		"/view",
		`"version":1,`,
		`{"kind":"table","columns":["id","dest"],"rows":[["1","2"]]}`,
	)

	publish := func() {
		t.Helper()

		tag = f.call(t, owner, http.MethodPost, url+"/publish", "", tag, 204).
			Header().Get(httplib.HeaderETag)
	}
	publish()

	const (
		gauge  = `{"kind":"gauge","label":"id","value":1,"warning":0,"critical":1,"min":0,"max":100}`
		points = `"points":[{"x":"1","position":0,"y":1}]`
	)

	check(viewer, "/view", `"version":2,`, gauge)

	for _, kind := range []string{"pie", "doughnut"} {
		save(`"kind":"` + kind + `","x":"id","y":"id"`)
		check(
			owner,
			"/preview",
			"",
			`{"kind":"`+kind+`","label":"id",`+points+`}`,
		)
	}

	for _, kind := range []string{"bar", "area"} {
		save(`"kind":"` + kind + `","x":"id","series":[{"field":"id"}]`)
		check(
			owner,
			"/preview",
			"",
			`{"kind":"`+kind+`","series":[{"label":"id","as":"`+kind+`",`+points+`}]}`,
		)
	}

	save(
		`"kind":"combo","x":"id","series":[{"field":"id","as":"bar"},{"field":"id","as":"line"}]`,
	)

	const combo = `{"kind":"combo","series":[{"label":"id","as":"bar",` + points +
		`},{"label":"id","as":"line",` + points + `}]}`

	check(owner, "/preview", "", combo)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":2,`, gauge)
	publish()
	check(viewer, "/view", `"version":3,`, combo)

	const histogram = `{"kind":"histogram","columns":["От","До","Частота"],"samples":[[1,1,1]]}`

	for _, tc := range []struct{ settings, expected string }{
		{
			`"kind":"scatter","x":"id","y":"id"`,
			`{"kind":"scatter","columns":["id","id"],"samples":[[1,1]]}`,
		},
		{
			`"kind":"bubble","x":"id","y":"id","size":"id"`,
			`{"kind":"bubble","columns":["id","id","id"],"samples":[[1,1,1]]}`,
		},
		{
			`"kind":"heatmap","x":"id","y":"id","value":"id"`,
			`{"kind":"heatmap","columns":["id","id","id"],"samples":[["1","1",1]]}`,
		},
		{
			`"kind":"boxplot","x":"id","y":"id"`,
			`{"kind":"boxplot","columns":["id","Минимум","Q1","Медиана","Q3","Максимум"],"samples":[["1",1,1,1,1,1]]}`,
		},
		{`"kind":"histogram","y":"id","bins":2`, histogram},
	} {
		save(tc.settings)
		check(owner, "/preview", "", tc.expected)
	}

	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":3,`, combo)
	publish()
	check(viewer, "/view", `"version":4,`, histogram)

	for _, kind := range []string{"treemap", "sankey"} {
		save(`"kind":"` + kind + `","x":"id","y":"dest","value":"id"`)
		check(
			owner,
			"/preview",
			"",
			`{"kind":"`+kind+`","columns":["id","dest","id"],"samples":[["1","2",1]]}`,
		)
	}

	const waterfall = `{"kind":"waterfall","columns":["id","dest","Накопленная сумма"],"samples":[["1",2,2]]}`

	save(`"kind":"waterfall","x":"id","y":"dest"`)
	check(owner, "/preview", "", waterfall)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":4,`, histogram)
	publish()
	check(viewer, "/view", `"version":5,`, waterfall)

	const pivot = `{"kind":"pivot","columns":["id","2","Итого"],"rows":[["1","1","1"],["Итого","1","1"]]}`

	save(`"kind":"pivot","x":"id","y":"dest","value":"id"`)
	check(owner, "/preview", "", pivot)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":5,`, waterfall)
	publish()
	check(viewer, "/view", `"version":6,`, pivot)

	const formatted = `{"kind":"conditional_table","columns":["id","dest"],"rows":[["1","2"]],"column":0,"statuses":["critical"],"warning":0,"critical":1}`

	save(`"kind":"conditional_table","y":"id","warning":0,"critical":1`)
	check(owner, "/preview", "", formatted)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":6,`, pivot)
	publish()
	check(viewer, "/view", `"version":7,`, formatted)

	const times = "now() as started, now() as finished, 'API' as task, 'Проверка' as status"

	body = strings.Replace(body, "1 as id, 2 as dest", times, 1)

	checkView := func(token, suffix, expected string) {
		t.Helper()

		rec := f.call(t, token, http.MethodPost, url+suffix, "{}", "", 200)
		validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}"+suffix, rec)

		var result struct {
			Panels map[string]struct {
				Visualization json.RawMessage `json:"visualization"`
			} `json:"panels"`
		}

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.JSONEq(
			t,
			expected,
			string(result.Panels["sales"].Visualization),
		)
	}
	checkTime := func(token, suffix, kind, extra string) {
		t.Helper()

		checkView(
			token,
			suffix,
			`{"kind":"`+kind+`","time_zone":"UTC","intervals":[{"label":"API","start":0,"end":3600000`+extra+`}]}`,
		)
	}

	const bindings = `,"x":"started","y":"finished","value":"task"`

	for _, kind := range []string{"timeline", "gantt", "calendar"} {
		save(`"kind":"` + kind + `"` + bindings)

		extra := ""
		if kind == "calendar" {
			extra = `,"days":["1970-01-01"]`
		}

		checkTime(owner, "/preview", kind, extra)
	}

	save(`"kind":"state_history"` + bindings + `,"state":"status"`)
	checkTime(owner, "/preview", "state_history", `,"state":"Проверка"`)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	check(viewer, "/view", `"version":7,`, formatted)
	publish()
	checkTime(viewer, "/view", "state_history", `,"state":"Проверка"`)

	body = strings.Replace(body, times,
		"37 as lon, 55 as lat, 'ru' as country", 1)

	save(`"kind":"map","x":"lon","y":"lat","value":"country"`)
	checkView(
		owner,
		"/preview",
		`{"kind":"map","columns":["lon","lat","country"],"samples":[[37,55,"ru"]]}`,
	)
	save(`"kind":"geo_points","x":"lon","y":"lat","value":"lat"`)
	checkView(
		owner,
		"/preview",
		`{"kind":"geo_points","columns":["lon","lat","lat"],"samples":[[37,55,55]]}`,
	)

	const regions = `{"kind":"geo_regions","columns":["country","lon"],"samples":[["RU",37]]}`

	save(`"kind":"geo_regions","x":"country","value":"lon"`)
	checkView(owner, "/preview", regions)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	checkTime(viewer, "/view", "state_history", `,"state":"Проверка"`)
	publish()
	checkView(viewer, "/view", regions)

	save(`"kind":"logs","x":"lat","y":"country","value":"lon"`)
	checkView(
		owner,
		"/preview",
		`{"kind":"logs","columns":["lat","country","lon"],"rows":[["55","ru","37"]]}`,
	)
	save(`"kind":"json","value":"country"`)
	checkView(
		owner,
		"/preview",
		`{"kind":"json","columns":["country"],"rows":[["ru"]]}`,
	)
	save(`"kind":"events","x":"lon","value":"country"`)
	checkView(owner, "/preview",
		`{"kind":"events","columns":["lon","country"],"rows":[["37","ru"]]}`)

	const status = `{"kind":"service_status","columns":["country","lat"],"rows":[["ru","55"]]}`

	save(`"kind":"service_status","x":"country","value":"lat"`)
	checkView(owner, "/preview", status)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)
	checkView(viewer, "/view", regions)
	publish()
	checkView(viewer, "/view", status)

	body = strings.Replace(
		body,
		`"source":`,
		`"actions":[{"kind":"details","column":"country"}],"source":`,
		1,
	)

	save(`"kind":"table"`)

	checkActions := func(token, suffix string, expected []dsl.DashboardAction) {
		t.Helper()

		rec := f.call(t, token, http.MethodPost, url+suffix, "{}", "", 200)
		validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}"+suffix, rec)

		var result service.DashboardResult

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, expected, result.Panels["sales"].Actions)
	}
	actions := []dsl.DashboardAction{{Kind: "details", Column: "country"}}
	checkActions(owner, "/preview", actions)
	checkActions(viewer, "/view", nil)
	publish()
	checkActions(viewer, "/view", actions)
}

func TestPostgresDashboardStatic(t *testing.T) {
	t.Parallel()

	const body = `{"name":"Sales","definition":{"schema_version":2,
 "panels":[{"id":"note","static":{"kind":"text","content":"План\nпродаж"}},
 {"id":"line","static":{"kind":"divider"}}],"items":[{"panel":"note"},{"panel":"line"}]}}`

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	created := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	grants := fmt.Sprintf(
		`{"owner_id":%q,"everyone":"view","users":[],"groups":[]}`,
		ownerID,
	)

	tag = f.call(t, owner, http.MethodPut, url+"/access", grants, tag, 204).
		Header().Get(httplib.HeaderETag)

	publish := func() {
		t.Helper()

		tag = f.call(t, owner, http.MethodPost, url+"/publish", "", tag, 204).
			Header().Get(httplib.HeaderETag)
	}
	publish()

	draft := strings.Replace(
		body,
		`"text","content":"План\nпродаж"`,
		`"markdown","content":"**Итоги**"`,
		1,
	)

	tag = f.call(t, owner, http.MethodPut, url+"/draft", draft, tag, 204).
		Header().Get(httplib.HeaderETag)
	f.call(t, viewer, http.MethodPost, url+"/preview", "{}", "", 403)

	check := func(token, suffix, request, want string) {
		t.Helper()

		rec := f.call(t, token, http.MethodPost, url+suffix, request, "", 200)
		validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}"+suffix, rec)

		var result struct {
			Panels json.RawMessage `json:"panels"`
		}

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.JSONEq(t, want, string(result.Panels))
	}

	const (
		selection = `{"panels":["note"]}`
		current   = `{"note":{"static":{"kind":"markdown","content":"**Итоги**"}},"line":{"static":{"kind":"divider"}}}`
	)

	check(owner, "/preview", "{}", current)
	check(
		viewer,
		"/view",
		selection,
		`{"note":{"static":{"kind":"text","content":"План\nпродаж"}}}`,
	)
	publish()
	check(viewer, "/view", "{}", current)
}
