package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/export/table"
	"prism/internal/pipeline"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

type sampleSource struct{ calls atomic.Int32 }

func (s *sampleSource) FetchSource(
	context.Context,
	collector.SourceRequest,
) (*table.Table, error) {
	s.calls.Add(1)

	data := &table.Table{
		Columns: []table.Column{
			{Name: "day", Type: table.String},
			{Name: "amount", Type: table.Integer},
			{Name: "blank", Type: table.String},
		},
	}
	for i := range 150 {
		data.Rows = append(
			data.Rows,
			[]any{
				fmt.Sprintf("day-%03d", i),
				int64(9007199254740993) + int64(i),
				"",
			},
		)
	}

	data.Rows[0][2] = nil

	return data, nil
}

// TestPostgresPreviewRender проверяет повторную отрисовку на неизменной выборке автора.
func TestPostgresPreviewRender(t *testing.T) {
	f, snapshots := newPreviewFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	_, viewer := f.account(t, auth.RoleViewer)
	source := new(sampleSource)
	startPreviewWithSource(t, f, snapshots, source)

	const (
		rows    = `[{"blocks":[{"id":"sample","type":"table","w":12,"table":"pg"}]}]`
		page    = `{"orientation":"portrait","header":"${report.title} ${run.time} ${params.label}","footer":"${period_from} ${period_to}"}`
		initial = `{"page":` + page + `,"rows":` + rows + `}`
		body    = `{"mode":"preview","scope":"branch","node_id":"out","params":{"label":"Регион"},"dsl":{
    "schema_version":2,"title":"Report","parameters":[{"name":"label","type":"string","required":true}],
    "nodes":[{"id":"pg","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}},
    {"id":"out","component":"snk.report","inputs":["pg"],"properties":{"title":"Итог","formats":["html"],"layout":` + initial + `}}]}}`
		request = `{"node_id":"out","title":"Итог","layout":` + initial + `}`
	)

	accepted := postTestPreview(f, owner, "r20-sample-preview", body)
	require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())

	id := acceptedRunID(t, accepted)
	url := accepted.Header().Get(httplib.Location)
	download := url + "/artifacts/" + id.String()
	require.Eventually(
		t,
		func() bool { return readTestPreview(f, owner, download).Code == http.StatusOK },
		8*time.Second,
		25*time.Millisecond,
	)

	before := readTestPreview(f, owner, download).Body.Bytes()

	var original pipeline.PreviewResult

	require.NoError(t, json.Unmarshal(before, &original))
	require.Equal(t, 150, original.Tables[0].RowCount)

	render := func(token, payload string, status int) pipeline.PreviewResult {
		t.Helper()

		req := httptest.NewRequest(
			http.MethodPost,
			url+"/preview/render",
			strings.NewReader(payload),
		)
		req.Header.Set(httplib.ContentType, "application/json")
		req.Header.Set(httplib.Authorization, "Bearer "+token)

		response := httptest.NewRecorder()
		f.mux.ServeHTTP(response, req)
		require.Equal(t, status, response.Code, response.Body.String())

		if status == http.StatusOK {
			require.Equal(
				t,
				"no-store",
				response.Header().Get(httplib.CacheControl),
			)
		}

		var result pipeline.PreviewResult

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))

		if status != http.StatusOK {
			require.NotContains(t, response.Body.String(), "day-")
			require.NotContains(t, response.Body.String(), "Регион")
		}

		return result
	}
	result := render(owner, request, http.StatusOK)
	require.Equal(t, original.HTML, result.HTML)
	require.Equal(t, []string{}, result.ScriptHashes)
	require.Contains(t, result.HTML, "day-099")
	require.NotContains(t, result.HTML, "day-100")

	const tabs = `{"page":` + page + `,"tabs":[{"id":"one","title":"Выручка","rows":` + rows + `}]}`

	changed := strings.Replace(request, initial, tabs, 1)
	out := render(
		owner,
		strings.Replace(changed, "Итог", "Продажи", 1),
		http.StatusOK,
	)
	require.Contains(t, out.HTML, "Продажи")
	require.Contains(t, out.HTML, "Выручка")
	require.Contains(t, out.HTML, "day-099")
	require.NotContains(t, out.HTML, "day-100")
	render(other, request, http.StatusNotFound)
	render(viewer, request, http.StatusForbidden)
	render(
		owner,
		strings.Replace(request, `"out"`, `"pg"`, 1),
		http.StatusNotFound,
	)
	render(
		owner,
		strings.Replace(request, `"pg"`, `"unavailable"`, 1),
		http.StatusUnprocessableEntity,
	)
	render(
		owner,
		strings.Replace(request, `"w":12`, `"w":13`, 1),
		http.StatusUnprocessableEntity,
	)
	render(owner, `{"rows":[]}`, http.StatusBadRequest)
	require.Equal(t, before, readTestPreview(f, owner, download).Body.Bytes())
	require.EqualValues(t, 1, source.calls.Load())

	var count int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from runs").Scan(&count),
	)
	require.Equal(t, 1, count)
	execArtifactSQL(
		t,
		f,
		"update artifacts set expires_at=now() where run_id=$1",
		id,
	)
	render(owner, request, http.StatusGone)
	execArtifactSQL(
		t,
		f,
		"update runs set finished_at = now() - interval '1 hour' where id = $1",
		id,
	)

	_, err := f.artifacts.Cleanup(t.Context())
	require.NoError(t, err)
	render(owner, request, http.StatusGone)
	render(other, request, http.StatusNotFound)
	execArtifactSQL(
		t,
		f,
		"update accounts set role='viewer' where id=$1",
		ownerID,
	)
	render(owner, request, http.StatusForbidden)
}
