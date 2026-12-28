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
	"prism/internal/export/document"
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

	render := func(token, payload string, status int) renderedSample {
		t.Helper()

		return renderPreview(t, f, url, token, payload, status)
	}
	result := render(owner, request, http.StatusOK)
	require.Equal(t, original.HTML, result.HTML)
	require.Equal(t, []string{}, result.ScriptHashes)
	require.Contains(t, result.HTML, "day-099")
	require.NotContains(t, result.HTML, "day-100")

	// @E01 № 133. Ошибка поля не скрывает исправную таблицу на той же выборке.
	const mixed = `[{"blocks":[{"id":"sample","type":"table","w":6,"table":"pg"},{"id":"broken","type":"table","w":6,"table":"pg","columns":[{"field":"incorrect"}]}]}]`

	partial := render(
		owner,
		strings.Replace(request, rows, mixed, 1),
		http.StatusOK,
	)
	require.Contains(t, partial.HTML, "day-099")
	require.Len(t, partial.Blocks, 2)
	require.Equal(t, "sample", partial.Blocks[0].ID)
	require.Equal(t, "ok", partial.Blocks[0].Status)
	require.Nil(t, partial.Blocks[0].Error)

	broken := partial.Blocks[1]
	require.Equal(t, "broken", broken.ID)
	require.Equal(t, "error", broken.Status)
	require.NotNil(t, broken.Error)
	require.Equal(t, "/columns/0/field", broken.Error.Path)
	require.NotEmpty(t, broken.Error.Code)
	require.NotEmpty(t, broken.Error.Message)
	require.NotContains(t, broken.Error.Message, "day-")
	render(
		owner,
		strings.Replace(
			strings.Replace(request, rows, mixed, 1),
			"broken",
			"sample",
			1,
		),
		http.StatusUnprocessableEntity,
	)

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

// @D08 № 051. Вторая обработка и рендер не должны обращаться к коллектору.
func TestPostgresD08SampleExecution(t *testing.T) {
	f, snapshots := newPreviewFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	_, viewer := f.account(t, auth.RoleViewer)
	source := new(sampleSource)
	startPreviewWithSource(t, f, snapshots, source)

	const (
		draft  = "31284a41-86fb-47d7-afcd-d7192bfb88c3"
		prefix = `{"mode":"preview","scope":"branch","sample_draft_id":"` + draft + `",`
		layout = `{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"sample","type":"table","w":12,"table":"data"}]}]}`
		nodes  = `"dsl":{"schema_version":2,"nodes":[
			{"id":"east","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}},
			{"id":"west","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 2"}},
			{"id":"summary","component":"xf.sql","inputs":["east","west"],"properties":{"sql":"SELECT count(*) AS total FROM east JOIN west USING(day)"}},
			{"id":"calc","component":"xf.lua","inputs":["summary"],"properties":{"script":"return {data={{value=inputs.summary.records[1].total + 1}}}","outputs":[{"name":"data"}]}},
			{"id":"verify","component":"qa.assert","inputs":["calc"],"properties":{"sql":"SELECT value > 100 AS ok FROM data","on_fail":"fail"}},
			{"id":"out","component":"snk.report","inputs":["calc","verify"],"properties":{"title":"Итог","formats":["html"],"layout":` + layout + `}}
		]}}`
	)

	post := func(token, key, payload string, status int) *httptest.ResponseRecorder {
		t.Helper()

		response := postTestPreview(f, token, key, payload)
		require.Equal(t, status, response.Code, response.Body.String())

		return response
	}
	run := func(token, key, body, state string) (string, string) {
		t.Helper()

		response := post(token, key, body, http.StatusAccepted)
		url := response.Header().Get(httplib.Location)

		var journal string

		require.Eventually(t, func() bool {
			journal = readTestPreview(f, token, url).Body.String()

			return strings.Contains(journal, `"state":"succeeded"`) ||
				strings.Contains(journal, `"state":"failed"`)
		}, 8*time.Second, 25*time.Millisecond)
		require.Contains(t, journal, `"state":"`+state+`"`)

		id := acceptedRunID(t, response).String()
		if state == "failed" {
			require.Contains(t, journal, `"artifacts":[]`)

			return id, journal
		}

		return id, readArtifact(
			t,
			f,
			token,
			url+"/artifacts/"+id,
			http.StatusOK,
			"",
		).Body.String()
	}
	capture := func(name string) string {
		id, _ := run(
			owner,
			"sample-capture-"+name,
			prefix+`"sample":"manual","node_id":"`+name+`",`+nodes,
			"succeeded",
		)

		return id
	}
	east, west := capture("east"), capture("west")
	refs := `"sample_runs":{"east":"` + east + `","west":"` + west + `"}`
	body := prefix + refs + `,"node_id":"out",` + nodes
	post(viewer, "sample-viewer-key", body, http.StatusForbidden)

	for _, invalid := range []string{
		strings.Replace(body, refs, `"sample_runs":{}`, 1),
		strings.Replace(body, refs, `"sample":"manual",`+refs, 1),
		strings.Replace(body, east, "00000000-0000-0000-0000-000000000000", 1),
		strings.Replace(body, `"sample_draft_id":"`+draft+`",`, "", 1),
	} {
		post(owner, "sample-invalid-key", invalid, http.StatusBadRequest)
	}

	for _, invalid := range []string{
		strings.Replace(body, refs, `"sample_runs":{"east":"`+east+`"}`, 1),
		strings.Replace(body, `"west":`, `"other":`, 1),
		strings.Replace(body, `"node_id":"out"`, `"node_id":"east"`, 1),
	} {
		post(
			owner,
			"sample-invalid-key",
			invalid,
			http.StatusUnprocessableEntity,
		)
	}

	const key = "sample-first-run"

	id, raw := run(owner, key, body, "succeeded")
	require.Contains(t, raw, `"sampled":true`)
	require.Contains(t, raw, `"input_node_id":"calc"`)
	require.Contains(t, raw, `"rows":[[151]]`)

	page := renderPreview(
		t,
		f,
		"/api/v1/runs/"+id,
		owner,
		`{"node_id":"out","title":"Сводка","layout":`+layout+`}`,
		http.StatusOK,
	)
	require.Contains(t, page.HTML, "Сводка")
	require.Contains(t, page.HTML, "151")

	reordered := strings.Replace(
		body,
		refs,
		`"sample_runs":{"west":"`+west+`","east":"`+east+`"}`,
		1,
	)
	replay := post(owner, key, reordered, http.StatusAccepted)
	require.Equal(t, id, acceptedRunID(t, replay).String())
	post(owner, key, strings.Replace(body, east, west, 1), http.StatusConflict)

	changed := strings.Replace(body, "count(*)", "count(*) + 10", 1)

	changed = strings.Replace(changed, "total + 1", "total + 2", 1)
	_, raw = run(owner, "sample-second-run", changed, "succeeded")
	require.Contains(t, raw, `"rows":[[162]]`)

	for _, tc := range []struct{ key, token, body string }{
		{"sample-foreign-key", other, body},
		{"sample-stale-key", owner, strings.Replace(body, "SELECT 1", "SELECT 3", 1)},
		{"sample-wrong-key", owner, strings.Replace(body, east, west, 1)},
	} {
		_, journal := run(tc.token, tc.key, tc.body, "failed")
		require.Contains(t, journal, "sample_unavailable")
		require.Contains(t, journal, `"node_id":"east"`)
		require.NotContains(t, journal, `"node_id":"west"`)
	}

	execArtifactSQL(
		t,
		f,
		"update accounts set role='viewer' where id=$1",
		ownerID,
	)
	post(owner, "sample-revoked-key", body, http.StatusForbidden)
	require.Equal(t, int32(2), source.calls.Load())
}

type renderedSample struct {
	pipeline.PreviewResult

	Blocks []document.PreviewBlock `json:"blocks"`
}

func renderPreview(
	t *testing.T,
	f *webRunFixture,
	url, token, payload string,
	status int,
) renderedSample {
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

	var result renderedSample

	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))

	if status != http.StatusOK {
		require.NotContains(t, response.Body.String(), "day-")
		require.NotContains(t, response.Body.String(), "Регион")
	}

	return result
}
