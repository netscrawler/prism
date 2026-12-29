//go:build chromium

package tests

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"path"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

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
