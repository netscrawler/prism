package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	dashboardList  = "/api/v1/dashboards"
	dashboardCheck = "/sources/check"
	blankDashboard = `{"name":"Sales","description":"","definition":{"schema_version":2,"panels":[]}}`
)

func dashboardWithDataset(id string) string {
	return fmt.Sprintf(`{"name":"Sales","definition":{"schema_version":2,
 "nodes":[{"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders"}}],
 "panels":[{"id":"a","nodes":[{"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders","version":1}}]}],
 "items":[{"panel":"a"}]}}`, id)
}

func TestPostgresDashboardDependencies(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleEditor)
	ds, dsTag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	body := dashboardWithDataset(path.Base(ds))
	f.call(t, other, http.MethodPost, dashboardList, body, "", 422)

	created := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	_, err := f.pool.Exec(
		t.Context(),
		"insert into dataset_grants(dataset_id,level) values($1,'view')",
		path.Base(ds),
	)
	require.NoError(t, err)

	list := func(token string) string {
		t.Helper()

		return f.call(
			t,
			token,
			http.MethodGet,
			ds+consumersPath,
			"",
			"",
			200,
		).Body.String()
	}
	require.JSONEq(t, emptyConsumers, list(other))

	invalid := strings.Replace(body, `"version":1`, `"version":2`, 1)
	f.call(t, owner, http.MethodPut, url+"/draft", invalid, tag, 422)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"kind":"dashboard","id":"%[1]s","name":"Sales","href":"/dashboards/%[1]s"}],"total":1}`,
			path.Base(url),
		),
		list(owner),
	)
	f.call(t, owner, http.MethodDelete, ds, "", dsTag, 409)
	f.call(t, owner, http.MethodPost, ds+"/archive", "", dsTag, 409)

	grant := url + "/datasets/" + path.Base(ds)
	f.call(t, owner, http.MethodPut, grant, "", dsTag, 204)

	save := func(input string) {
		t.Helper()

		rec := f.call(t, owner, http.MethodPut, url+"/draft", input, tag, 204)

		tag = rec.Header().Get(httplib.HeaderETag)
	}
	save(blankDashboard)
	require.JSONEq(t, emptyConsumers, list(owner))
	f.call(t, owner, http.MethodPut, grant, "", dsTag, 404)
	save(body)
	f.call(t, owner, http.MethodGet, url+dashboardCheck, "", "", 403)
	f.call(t, owner, http.MethodPost, url+"/archive", "", tag, 204)
	f.call(t, owner, http.MethodDelete, ds, "", dsTag, 204)
}

func TestPostgresDashboardSourcePermissions(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	viewerID, viewer := f.account(t, auth.RoleViewer)
	editorID, editor := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	connTag := httplib.ETag("connection", conn, 1)
	base, _ := f.publishedDataset(t, owner, conn)
	ds, tag := f.createDataset(t, owner, datasetFrom(base))
	pub := f.call(t, owner, http.MethodPost, ds+"/publish", "", tag, 200)
	dsTag := pub.Header().Get(httplib.HeaderETag)
	body := dashboardWithDataset(path.Base(ds))

	body = strings.Replace(
		body,
		`"nodes":[`,
		`"nodes":[`+strings.Replace(datasetSource, "orders", "direct", 1)+",",
		1,
	)
	f.call(t, editor, http.MethodPost, dashboardList, body, "", 422)

	create := func() string {
		t.Helper()

		return f.call(t, owner, http.MethodPost, dashboardList, body, "", 201).
			Header().
			Get(httplib.Location)
	}
	url := create()
	other := create()
	check := func(status int) {
		t.Helper()

		rec := f.call(
			t,
			viewer,
			http.MethodGet,
			url+dashboardCheck,
			"",
			"",
			status,
		)
		require.NotContains(t, rec.Body.String(), "SECRET")
	}
	check(404)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'view'),($1,$3,'edit')`,
		path.Base(url),
		viewerID,
		editorID,
	)
	require.NoError(t, err)
	check(404)
	f.call(
		t,
		owner,
		http.MethodPost,
		url+"/publish",
		"",
		httplib.ETag("dashboard", path.Base(url), 1),
		204,
	)
	f.call(t, viewer, http.MethodGet, url+"/draft", "", "", 403)
	f.call(t, viewer, http.MethodGet, ds, "", "", 404)
	check(403)

	source := url + "/connections/" + conn
	grant := url + "/datasets/" + path.Base(ds)

	f.call(t, owner, http.MethodPut, source, "", "", 428)
	f.call(
		t,
		owner,
		http.MethodPut,
		source,
		"",
		httplib.ETag("connection", conn, 2),
		409,
	)
	f.call(t, owner, http.MethodPut, grant, "", tag, 409)
	f.call(t, owner, http.MethodPut, grant, "", dsTag, 204)
	check(403)
	f.call(t, owner, http.MethodPut, source, "", connTag, 204)
	check(204)
	f.call(t, owner, http.MethodGet, other+dashboardCheck, "", "", 403)
	f.call(t, owner, http.MethodDelete, base+"/connections/"+conn, "", "", 204)
	check(403)
	f.call(
		t,
		owner,
		http.MethodPut,
		base+"/connections/"+conn,
		"",
		connTag,
		204,
	)
	check(204)
	f.call(t, owner, http.MethodDelete, grant, "", "", 204)
	check(403)
	f.call(t, owner, http.MethodPut, grant, "", dsTag, 204)
	check(204)

	_, err = f.pool.Exec(
		t.Context(),
		"update source_access set everyone_mask=3 where id=$1",
		conn,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"insert into dataset_grants(dataset_id,account_id,level) values ($1,$2,'use')",
		path.Base(ds),
		editorID,
	)
	require.NoError(t, err)

	for _, pair := range []struct{ url, etag string }{{source, connTag}, {grant, dsTag}} {
		f.call(t, editor, http.MethodPut, pair.url, "", pair.etag, 403)
		f.call(t, editor, http.MethodDelete, pair.url, "", "", 403)
	}

	check(204)

	_, err = f.pool.Exec(
		t.Context(),
		"update dashboards set owner_id=$1 where id=$2",
		editorID,
		path.Base(url),
	)
	require.NoError(t, err)
	f.call(t, owner, http.MethodGet, url, "", "", 404)
	f.call(t, owner, http.MethodDelete, source, "", "", 204)
	check(403)
	f.call(t, owner, http.MethodDelete, grant, "", "", 204)

	_, err = f.pool.Exec(
		t.Context(),
		"delete from dashboard_grants where account_id=$1",
		viewerID,
	)
	require.NoError(t, err)
	check(404)
}

func TestPostgresDashboardIndependentApproval(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	ds, tag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	extra := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login,revision)
 values($1,'extra','postgres','{}',$2,'owner',1)`,
		extra,
		ownerID,
	)
	require.NoError(t, err)

	node := strings.NewReplacer("orders", "direct", `"pg"`, `"extra"`).
		Replace(datasetSource)
	body := strings.Replace(
		dashboardWithDataset(path.Base(ds)),
		`"nodes":[`,
		`"nodes":[`+node+",",
		1,
	)
	url := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201).
		Header().
		Get(httplib.Location)

	_, err = f.pool.Exec(
		t.Context(),
		"delete from connections where id=$1",
		extra,
	)
	require.NoError(t, err)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/datasets/"+path.Base(ds),
		"",
		tag,
		204,
	)
	f.call(t, owner, http.MethodGet, url+dashboardCheck, "", "", 403)
}

func TestPostgresDashboardCheckAfterArchive(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	url := f.call(t, owner, http.MethodPost, dashboardList, blankDashboard, "", 201).
		Header().
		Get(httplib.Location)
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(
		ctx,
		"update dashboards set archived=true where id=$1",
		path.Base(url),
	)
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodGet,
		url+dashboardCheck,
		nil,
	)
	req.Header.Set(httplib.Authorization, "Bearer "+owner)

	done := make(chan int, 1)

	go func() {
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)

		done <- rec.Code
	}()

	require.Eventually(t, func() bool {
		var waiting bool

		err := f.pool.QueryRow(ctx, `select exists(select from pg_stat_activity where $1=any(pg_blocking_pids(pid)))`, tx.Conn().PgConn().PID()).
			Scan(&waiting)

		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))
	require.Equal(t, 404, <-done)
}

func TestPostgresDashboardPublishedSources(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	conn := f.datasetConnection(t, ownerID)
	a, aTag := f.publishedDataset(t, owner, conn)
	b, _ := f.publishedDataset(t, owner, conn)
	initial := dashboardWithDataset(path.Base(a))
	created := f.call(
		t,
		owner,
		http.MethodPost,
		dashboardList,
		initial,
		"",
		201,
	)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	_, err := f.pool.Exec(
		t.Context(),
		"insert into dashboard_grants(dashboard_id,level) values ($1,'view')",
		path.Base(url),
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"insert into dataset_grants(dataset_id,level) values ($1,'view'),($2,'view')",
		path.Base(a),
		path.Base(b),
	)
	require.NoError(t, err)

	consumers := func(ds string) string {
		t.Helper()

		return f.call(
			t,
			viewer,
			http.MethodGet,
			ds+consumersPath,
			"",
			"",
			200,
		).Body.String()
	}
	require.JSONEq(t, emptyConsumers, consumers(a))

	grant := url + "/datasets/" + path.Base(a)
	f.call(t, owner, http.MethodPut, grant, "", aTag, 204)

	write := func(method, suffix, body string) {
		t.Helper()

		tag = f.call(t, owner, method, url+suffix, body, tag, 204).
			Header().
			Get(httplib.HeaderETag)
	}
	write(http.MethodPost, "/publish", "")

	next := strings.Replace(
		dashboardWithDataset(path.Base(b)),
		"Sales",
		"Private",
		1,
	)
	write(http.MethodPut, "/draft", next)
	require.Contains(t, consumers(a), "Sales")
	require.JSONEq(t, emptyConsumers, consumers(b))
	f.call(t, viewer, http.MethodGet, url+dashboardCheck, "", "", 204)
	f.call(t, owner, http.MethodPost, a+"/archive", "", aTag, 409)
	write(http.MethodPost, "/publish", "")
	require.JSONEq(t, emptyConsumers, consumers(a))
	require.Contains(t, consumers(b), "Private")
	write(http.MethodPost, "/versions/1/rollback", "")
	f.call(t, viewer, http.MethodGet, url+dashboardCheck, "", "", 403)
	write(http.MethodPut, "/draft", next)
	write(http.MethodPost, "/publish", "")
	f.call(t, owner, http.MethodPost, a+"/archive", "", aTag, 204)
	f.call(t, owner, http.MethodPost, url+"/versions/1/rollback", "", tag, 422)

	draft := f.call(t, owner, http.MethodGet, url+"/draft", "", "", 200)
	require.Equal(t, tag, draft.Header().Get(httplib.HeaderETag))
	require.Contains(t, draft.Body.String(), "Private")

	visible := consumers(b)
	require.Contains(t, visible, "Private")
	require.Contains(t, visible, "/dashboards/"+path.Base(url))

	_, err = f.pool.Exec(
		t.Context(),
		"delete from dashboard_grants where dashboard_id=$1",
		path.Base(url),
	)
	require.NoError(t, err)
	require.JSONEq(t, emptyConsumers, consumers(b))
	require.JSONEq(
		t,
		emptyConsumers,
		f.call(
			t,
			viewer,
			http.MethodGet,
			dashboardList,
			"",
			"",
			200,
		).Body.String(),
	)
	f.call(t, viewer, http.MethodPost, url+"/view", "{}", "", 404)
}
