package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestPostgresDashboardExport(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(
		t,
		4096,
		map[string]collector.SourceFetcher{"src.postgres": sources},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	viewerID, viewer := f.account(t, auth.RoleViewer)
	conn := f.datasetConnection(t, ownerID)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,"nodes":[`+datasetSource+`],
 "panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"b","repeat":"city","source":{"scope":"shared","node":"orders","table":"orders"}},
 {"id":"note","static":{"kind":"text","content":"Hello"}}],
 "items":[{"panel":"a"},{"panel":"b"},{"panel":"note"}],
 "variables":[{"id":"city","type":"single","scope":"dashboard","column":"id","options":["1","2"]}]}}`,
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

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'view')`,
		path.Base(url),
		viewerID,
	)
	require.NoError(t, err)

	const (
		snapshot = `{"format":"html","version":1}`
		csv      = `{"format":"csv","version":1,"panels":[{"id":"a"}]}`
		xlsx     = `{"format":"xlsx","version":1,"panels":[{"id":"b","repeat":{"id":"city","value":"2"}},{"id":"b","repeat":{"id":"city","value":"1"}}]}`
	)

	endpoint := url + "/export"

	for _, body := range []string{csv, xlsx, snapshot} {
		f.call(t, viewer, http.MethodPost, endpoint, body, "", 403)
	}

	require.Zero(t, sources.postgres.Load())

	_, err = f.pool.Exec(
		t.Context(),
		`update dashboard_grants set level='export' where dashboard_id=$1 and account_id=$2`,
		path.Base(url),
		viewerID,
	)
	require.NoError(t, err)

	layout := f.call(
		t,
		viewer,
		http.MethodPost,
		url+"/view",
		`{"panels":[]}`,
		"",
		200,
	)
	require.Contains(t, layout.Body.String(), `"allow_export":true`)
	require.Contains(t, layout.Body.String(), `"export_panels":["a","b"]`)

	rec := f.call(t, viewer, http.MethodPost, endpoint, csv, "", 200)
	require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))
	require.Equal(
		t,
		"attachment; filename=dashboard.csv",
		rec.Header().Get(httplib.ContentDisposition),
	)
	require.Equal(
		t,
		"text/csv; charset=utf-8",
		rec.Header().Get(httplib.ContentType),
	)
	require.Equal(t, "\ufeffid\n1\n", rec.Body.String())

	rec = f.call(t, viewer, http.MethodPost, endpoint, xlsx, "", 200)
	require.Equal(
		t,
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		rec.Header().Get(httplib.ContentType),
	)

	book, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	sheets := book.GetSheetList()
	require.Len(t, sheets, 2)

	for i, want := range []string{"", "1"} {
		value, readErr := book.GetCellValue(sheets[i], "A2")
		require.NoError(t, readErr)
		require.Equal(t, want, value)
	}

	const stale = `"format":"csv","version":2,"panels":[{"id":"a"}]}`

	rec = f.call(t, owner, http.MethodPost, endpoint, "{"+stale, "", 409)
	require.Empty(t, rec.Header().Get(httplib.HeaderETag))
	require.NotContains(t, rec.Body.String(), "etag")
	f.call(
		t,
		owner,
		http.MethodPost,
		endpoint,
		`{"format":"csv","version":1,"panels":[{"id":"note"}]}`,
		"",
		422,
	)
	sources.failShared.Store(true)
	f.call(t, owner, http.MethodPost, endpoint, csv, "", 422)
	sources.failShared.Store(false)

	public := func(policy string) string {
		t.Helper()

		link := f.call(t, owner, http.MethodPost, url+"/links", policy, "", 201)

		var issued struct {
			URL string `json:"url"`
		}

		require.NoError(t, json.Unmarshal(link.Body.Bytes(), &issued))

		return "/api/v1/public/dashboards/" + path.Base(issued.URL) + "/export"
	}
	denied := public(`{"version":1}`)

	for _, body := range []string{csv, xlsx, snapshot} {
		f.call(t, owner, http.MethodPost, denied, body, "", 403)
	}

	allowed := public(
		`{"version":1,"allow_export":true,"password":"secret phrase","panels":["a"],"fixed_params":{"city":"2"}}`,
	)
	f.call(t, owner, http.MethodPost, allowed, csv, "", 401)

	rec = f.call(
		t,
		"",
		http.MethodPost,
		allowed,
		`{"password":"secret phrase",`+stale,
		"",
		409,
	)
	require.Empty(t, rec.Header().Get(httplib.HeaderETag))
	require.NotContains(t, rec.Body.String(), "etag")

	const base = `{"password":"secret phrase","version":1,"format":"csv",`

	rec = f.call(
		t,
		"",
		http.MethodPost,
		allowed,
		base+`"panels":[{"id":"a"}]}`,
		"",
		200,
	)
	require.Equal(t, "\ufeffid\n", rec.Body.String())
	require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))
	f.call(
		t,
		"",
		http.MethodPost,
		allowed,
		base+`"panels":[{"id":"a"}],"values":{"city":"1"}}`,
		"",
		422,
	)
	f.call(
		t,
		"",
		http.MethodPost,
		allowed,
		base+`"panels":[{"id":"b"}]}`,
		"",
		422,
	)

	checkRevocation := func(body string) {
		t.Helper()

		_, err := f.pool.Exec(
			t.Context(),
			`update dashboard_grants set level='export' where dashboard_id=$1 and account_id=$2`,
			path.Base(url),
			viewerID,
		)
		require.NoError(t, err)
		sources.postgres.Store(0)

		sources.started = make(chan struct{})
		sources.release = make(chan struct{})

		ctx, cancel := context.WithTimeout(
			auth.WithPrincipal(
				t.Context(),
				auth.Principal{AccountID: viewerID, Role: auth.RoleViewer},
			),
			10*time.Second,
		)

		defer cancel()

		var input service.DashboardExportRequest

		require.NoError(t, json.Unmarshal([]byte(body), &input))

		done := make(chan error, 1)

		go func() {
			_, exportErr := f.dashboards.Export(
				ctx,
				uuid.MustParse(path.Base(url)),
				input,
			)
			done <- exportErr
		}()

		select {
		case <-sources.started:
		case err = <-done:
			t.Fatalf("Экспорт завершился до вызова источника: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}

		_, err = f.pool.Exec(
			ctx,
			`update dashboard_grants set level='view' where dashboard_id=$1 and account_id=$2`,
			path.Base(url),
			viewerID,
		)

		close(sources.release)
		require.NoError(t, err)
		require.ErrorIs(t, <-done, auth.ErrPermissionDenied)
	}
	checkRevocation(csv)
	checkRevocation(snapshot)
}
