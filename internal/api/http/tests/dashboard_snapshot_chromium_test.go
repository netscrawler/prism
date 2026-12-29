//go:build chromium

package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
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

func TestPostgresDashboardSnapshots(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
 "panels":[{"id":"note","static":{"kind":"text","content":"Common note"}},
 {"id":"a","static":{"kind":"text","content":"Visible note"}},
 {"id":"b","static":{"kind":"text","content":"Private note"}}],
 "items":[{"panel":"note"}],"tabs":[{"id":"first","items":[{"panel":"a"}]},{"id":"second","items":[{"panel":"b"}]}]}}`,
	)
	endpoint := url + "/export"
	rec := f.call(
		t,
		owner,
		http.MethodPost,
		endpoint,
		`{"version":1,"format":"png","panels":[{"id":"a"}]}`,
		"",
		200,
	)
	require.Equal(t, "image/png", rec.Header().Get(httplib.ContentType))

	_, err := png.DecodeConfig(rec.Body)
	require.NoError(t, err)

	rec = f.call(
		t,
		owner,
		http.MethodPost,
		endpoint,
		`{"version":1,"format":"pdf","tabs":["second"]}`,
		"",
		200,
	)
	require.Equal(t, "application/pdf", rec.Header().Get(httplib.ContentType))
	require.True(t, bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF-")))

	link := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/links",
		`{"version":1,"allow_export":true,"tabs":["first"]}`,
		"",
		201,
	)

	var issued struct {
		URL string `json:"url"`
	}

	require.NoError(t, json.Unmarshal(link.Body.Bytes(), &issued))

	public := "/api/v1/public/dashboards/" + path.Base(issued.URL) + "/export"
	f.call(
		t,
		owner,
		http.MethodPost,
		public,
		`{"version":1,"format":"pdf","tabs":["second"]}`,
		"",
		422,
	)
	f.call(
		t,
		owner,
		http.MethodPost,
		public,
		`{"version":1,"format":"png","panels":[{"id":"b"}]}`,
		"",
		422,
	)

	rec = f.call(
		t,
		"",
		http.MethodPost,
		public,
		`{"version":1,"format":"html"}`,
		"",
		200,
	)
	require.Equal(
		t,
		"text/html; charset=utf-8",
		rec.Header().Get(httplib.ContentType),
	)
	require.Equal(
		t,
		"attachment; filename=dashboard.html",
		rec.Header().Get(httplib.ContentDisposition),
	)
	require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))

	body := rec.Body.String()
	require.Contains(t, body, "Common note")
	require.Contains(t, body, "Visible note")
	require.NotContains(t, body, "Private note")
	require.NotContains(t, body, issued.URL)
}

func TestPostgresDashboardSales(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixtureWithSources(t, 4096,
		map[string]collector.SourceFetcher{"src.postgres": &dashboardSources{}})
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	ds, tag := f.createDataset(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[{"id":"base","component":"src.postgres","connection":"pg","properties":{"query":"select 1 as id"}},
 {"id":"orders","component":"xf.sql","inputs":["base"],"properties":{
 "sql":"select 'East' as region, id*12500 as revenue from base union all select 'West', id*37500 from base"}}],
 "outputs":[{"node":"orders","table":"orders","columns":[{"name":"region","type":"string"},{"name":"revenue","type":"integer"}]}]}}`,
	)
	f.call(
		t,
		owner,
		http.MethodPut,
		ds+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	pub := f.call(t, owner, http.MethodPost, ds+"/publish", "", tag, 200)

	ctx, url := f.dashboardViewer(
		t,
		owner,
		fmt.Sprintf(`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[{"id":"orders","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}}],
 "panels":[{"id":"sales","layout":{"x":0,"y":0,"w":12,"h":4},
 "source":{"scope":"shared","node":"orders","table":"orders"},"visualization":{"kind":"table"}}],
 "items":[{"panel":"sales"}],
 "variables":[{"id":"region","type":"single","scope":"dashboard","column":"region","options":["East","West"]}]}}`, path.Base(ds)),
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

	check := func(data []byte, region, amount string) {
		t.Helper()

		var result service.DashboardResult

		require.NoError(t, json.Unmarshal(data, &result))

		panel := result.Panels["sales"]
		require.NotNil(t, panel.Visualization)
		require.Equal(t, [][]string{{region, amount}}, panel.Visualization.Rows)
	}

	const selectWest = `{"values":{"region":"West"}}`

	view := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/view",
		`{"values":{"region":"East"}}`,
		"",
		200,
	)
	check(view.Body.Bytes(), "East", "12\u00a0500")

	view = f.call(t, owner, http.MethodPost, url+"/view", selectWest, "", 200)
	check(view.Body.Bytes(), "West", "37\u00a0500")
	require.NotContains(t, view.Body.String(), "12500")

	link := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/links",
		`{"version":1,"allow_export":true,"fixed_params":{"region":"East"}}`,
		"",
		201,
	)

	var issued struct {
		URL string `json:"url"`
	}

	require.NoError(t, json.Unmarshal(link.Body.Bytes(), &issued))

	public := "/api/v1/public/dashboards/" + path.Base(issued.URL)
	f.call(t, "", http.MethodPost, public+"/view", selectWest, "", 422)

	guest := f.call(t, "", http.MethodPost, public+"/view", "{}", "", 200)
	check(guest.Body.Bytes(), "East", "12\u00a0500")
	require.NotContains(t, guest.Body.String(), "37500")

	snapshot := f.call(
		t,
		"",
		http.MethodPost,
		public+"/export",
		`{"version":1,"format":"html"}`,
		"",
		200,
	)
	_, body, ok := bytes.Cut(
		snapshot.Body.Bytes(),
		[]byte(`<script type="application/json" id="data">`),
	)
	require.True(t, ok)

	data, _, ok := bytes.Cut(body, []byte("</script>"))
	require.True(t, ok)
	check(data, "East", "12\u00a0500")
	require.NotContains(t, string(data), "West")

	_, err := f.dashboards.ValidateAlertColumn(
		ctx,
		uuid.MustParse(path.Base(url)),
		"sales",
		"revenue",
	)
	require.NoError(t, err)
}
