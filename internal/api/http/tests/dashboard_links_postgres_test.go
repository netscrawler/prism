package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardLinks(t *testing.T) {
	t.Parallel()

	const (
		definition = `{"name":"Sales","definition":{"schema_version":2,
 "panels":[{"id":"note","static":{"kind":"text","content":"Visible"}},
 {"id":"secret","static":{"kind":"text","content":"Hidden"}}],
 "tabs":[{"id":"home","items":[{"panel":"note"}]},{"id":"closed","items":[{"panel":"secret"}]}]}}`
		policy   = `{"version":1,"tabs":["home"],"password":"secret phrase","frame_ancestors":["https://portal.example.org"]}`
		password = `{"password":"secret phrase"}`
	)

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	_, url := f.dashboardViewer(t, owner, definition)
	links := url + "/links"
	_, err := f.pool.Exec(
		t.Context(),
		`insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'edit')`,
		path.Base(url),
		editorID,
	)
	require.NoError(t, err)
	f.call(t, editor, http.MethodPost, links, policy, "", 403)
	f.call(t, editor, http.MethodGet, links, "", "", 403)

	for _, input := range []string{
		`{"version":2}`,
		`{"version":1,"fixed_params":{"unknown":"1"}}`,
		`{"version":1,"panels":["unknown"]}`,
		`{"version":1,"expires_at":"2000-01-01T00:00:00Z"}`,
		`{"version":1,"frame_ancestors":["https://*.example.org"]}`,
	} {
		f.call(t, owner, http.MethodPost, links, input, "", 422)
	}

	issue := func(input string) (string, string) {
		t.Helper()

		rec := f.call(t, owner, http.MethodPost, links, input, "", 201)
		validateOpenAPIResponse(t, "POST "+dashboardList+"/{id}/links", rec)

		var issued struct {
			URL string `json:"url"`
		}

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &issued))

		token := path.Base(issued.URL)

		return issued.URL, "/api/v1/public/dashboards/" + token + "/view"
	}
	page, view := issue(policy)
	rec := f.call(t, owner, http.MethodGet, links, "", "", 200)
	validateOpenAPIResponse(t, "GET "+dashboardList+"/{id}/links", rec)
	require.NotContains(t, rec.Body.String(), path.Base(page))
	require.NotContains(t, rec.Body.String(), "secret phrase")

	var list struct {
		Items []struct {
			ID        string `json:"id"`
			Protected bool   `json:"protected"`
		} `json:"items"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Items, 1)
	require.True(t, list.Items[0].Protected)

	f.call(
		t,
		"",
		http.MethodGet,
		"/%73hared/dashboards/"+path.Base(page),
		"",
		"",
		404,
	)

	shell := f.call(t, "", http.MethodGet, page, "", "", 200)
	require.Contains(
		t,
		shell.Header().Get(httplib.ContentSecurityPolicy),
		"frame-ancestors https://portal.example.org;",
	)
	require.Equal(t, "no-referrer", shell.Header().Get("Referrer-Policy"))
	require.Equal(t, "no-store", shell.Header().Get(httplib.CacheControl))
	f.call(t, "", http.MethodPost, view, "{}", "", 401)
	f.call(
		t,
		owner,
		http.MethodPost,
		view,
		`{"password":"wrong password"}`,
		"",
		401,
	)

	guest := f.call(t, "", http.MethodPost, view, password, "", 200)
	validateOpenAPIResponse(
		t,
		"POST /api/v1/public/dashboards/{token}/view",
		guest,
	)
	require.Contains(t, guest.Body.String(), "Visible")
	require.NotContains(t, guest.Body.String(), "secret")
	require.NotContains(t, guest.Body.String(), "closed")
	f.call(
		t,
		"",
		http.MethodPost,
		view,
		`{"password":"secret phrase","panels":["secret"]}`,
		"",
		422,
	)
	f.call(t, "", http.MethodPost, view+"?download=csv", password, "", 404)

	endpoint := links + "/" + list.Items[0].ID
	f.call(t, editor, http.MethodDelete, endpoint, "", "", 403)
	f.call(t, owner, http.MethodDelete, endpoint, "", "", 204)

	unavailable := func() {
		t.Helper()
		f.call(t, "", http.MethodGet, page, "", "", 404)
		f.call(t, "", http.MethodPost, view, password, "", 404)
	}
	unavailable()

	page, view = issue(`{"version":1}`)
	shell = f.call(t, "", http.MethodGet, page, "", "", 200)
	require.Contains(
		t,
		shell.Header().Get(httplib.ContentSecurityPolicy),
		"frame-ancestors 'none'",
	)
	f.call(t, "", http.MethodPost, view, "{}", "", 200)

	_, err = f.pool.Exec(
		t.Context(),
		`update dashboard_links set expires_at=now() where dashboard_id=$1`,
		path.Base(url),
	)
	require.NoError(t, err)
	unavailable()

	page, view = issue(policy)

	draft := f.call(t, owner, http.MethodGet, url+"/draft", "", "", 200)
	f.call(
		t,
		owner,
		http.MethodPost,
		url+"/publish",
		"",
		draft.Header().Get(httplib.HeaderETag),
		204,
	)
	unavailable()
}

func TestPostgresDashboardLinkRevokedDuringQuery(t *testing.T) {
	t.Parallel()

	sources := &dashboardSources{}
	f := newScriptHTTPFixtureWithSources(
		t,
		1024,
		map[string]collector.SourceFetcher{"src.postgres": sources},
	)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,"nodes":[`+datasetSource+`],
 "panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"}}],"items":[{"panel":"a"}],
 "variables":[{"id":"city","type":"single","scope":"dashboard","column":"id","source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"id"}]}}`,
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

	links := url + "/links"
	f.call(
		t,
		owner,
		http.MethodPost,
		links,
		`{"version":1,"fixed_params":{"city":"2"}}`,
		"",
		422,
	)

	rec := f.call(
		t,
		owner,
		http.MethodPost,
		links,
		`{"version":1,"fixed_params":{"city":"1"}}`,
		"",
		201,
	)

	var issued struct {
		URL string `json:"url"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &issued))

	token := path.Base(issued.URL)
	view := "/api/v1/public/dashboards/" + token + "/view"

	sources.postgres.Store(0)

	sources.started = make(chan struct{})
	sources.release = make(chan struct{})

	f.call(t, "", http.MethodPost, view, `{"values":{"city":"2"}}`, "", 422)
	require.Zero(t, sources.postgres.Load())

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)

	defer cancel()

	done := make(chan error, 1)

	go func() {
		_, err := f.dashboards.ExecutePublic(
			ctx,
			token,
			"",
			service.DashboardQuery{},
		)
		done <- err
	}()

	select {
	case <-sources.started:
	case err := <-done:
		t.Fatalf("Расчёт завершился до вызова источника: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	var list struct {
		Items []service.DashboardLinkItem `json:"items"`
	}

	rec = f.call(t, owner, http.MethodGet, links, "", "", 200)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Items, 1)
	f.call(
		t,
		owner,
		http.MethodDelete,
		links+"/"+list.Items[0].ID.String(),
		"",
		"",
		204,
	)
	close(sources.release)
	require.ErrorIs(t, <-done, models.ErrNotFound)
}
