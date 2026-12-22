package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardClick(t *testing.T) {
	f := newWebRunFixture(t, 1)
	_, token := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	target := f.report(t, "html", true, false)
	ctx := t.Context()
	exec := func(query string, values ...any) {
		t.Helper()

		_, err := f.pool.Exec(ctx, query, values...)
		require.NoError(t, err)
	}

	exec(`
		update reports set dsl = (dsl::jsonb || '{"parameters":[{"name":"amount","type":"integer"},
			{"name":"day","type":"date"},{"name":"unrelated","type":"string","required":true}]}'::jsonb)::json
		where id in ($1,$2)
	`, report, target)

	clickMap := fmt.Sprintf(`{
		"amount":{"action":{"action":"filter","param":"amount","field":"value"},
			"rows":[{"value":9223372036854775807},{"value":"other"},null]},
		"day":{"action":{"action":"filter","param":"day","field":"value"},
			"rows":[{"value":"2026-03-19"}]},
		"target":{"action":{"action":"open_report","report":%q,"params":{"amount":"value"}},
			"rows":[{"value":9007199254740993}]},
		"self":{"action":{"action":"open_report","report":%q},"rows":[{}]},
		"url":{"action":{"action":"url"},"rows":[{"url":"https://docs.example.test/report"}]}
	}`, target, report)
	savedID, liveID, artifactID := uuid.New(), uuid.New(), uuid.New()
	exec(
		"insert into runs(id,kind,state,report_id) values ($1,'manual','succeeded',$2)",
		savedID,
		report,
	)
	exec(`insert into dashboard_versions
		(report_id,node_id,run_id,params,html_path,size_bytes,script_hashes,click_map,defaults)
		values ($1,'out',$2,'{}','unused',0,'{}',$3,true)`, report, savedID, clickMap)
	exec("delete from runs where id = $1", savedID)
	exec(
		`insert into artifacts(id,run_id,export_node,format,name,content_type,size_bytes,expires_at)
		values ($1,$2,'out','html','live.html','text/html',0,now() + interval '1 hour')`,
		artifactID,
		liveID,
	)
	exec(
		`insert into live_results(id,live_key,run_id,report_id,revision,node_id,state,artifact_id,click_map,expires_at)
		select $1,decode(repeat('00',32),'hex'),$1,id,revision,'out','succeeded',$2,$3,now() + interval '1 hour'
		from reports where id = $4`,
		liveID,
		artifactID,
		clickMap,
		report,
	)

	post := func(body string, status int) string {
		t.Helper()

		path := fmt.Sprintf(
			"/api/v1/reports/%s/dashboards/out/click",
			report,
		)
		req := httptest.NewRequestWithContext(
			ctx,
			http.MethodPost,
			path,
			strings.NewReader(body),
		)
		req.Header.Set(httplib.Authorization, "Bearer "+token)
		req.Header.Set(httplib.ContentType, "application/json")

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())

		return rec.Body.String()
	}
	saved := func(block string, row, status int) string {
		t.Helper()

		return post(
			fmt.Sprintf(
				`{"run_id":%q,"block_id":%q,"row_index":%d}`,
				savedID,
				block,
				row,
			),
			status,
		)
	}
	live := func(status int) string {
		t.Helper()

		return post(
			fmt.Sprintf(
				`{"result_id":%q,"block_id":"amount","row_index":0}`,
				liveID,
			),
			status,
		)
	}

	const wantAmount = `{"action":"filter","params":{"amount":9223372036854775807}}`

	require.Contains(t, saved("amount", 0, http.StatusOK), wantAmount)
	require.Contains(t, live(http.StatusOK), wantAmount)
	require.JSONEq(
		t,
		`{"action":"filter","params":{"day":"2026-03-19"}}`,
		saved("day", 0, http.StatusOK),
	)
	require.Contains(t, saved("target", 0, http.StatusOK), "9007199254740993")
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"action":"open_report","report_id":%q,"params":{"amount":9007199254740993}}`,
			target,
		),
		saved("target", 0, http.StatusOK),
	)
	require.JSONEq(
		t,
		`{"action":"url","url":"https://docs.example.test/report"}`,
		saved("url", 0, http.StatusOK),
	)
	require.Contains(
		t,
		saved("amount", 1, http.StatusUnprocessableEntity),
		"param_type",
	)
	saved("amount", 2, http.StatusNotFound)
	saved("amount", 3, http.StatusNotFound)
	saved("missing", 0, http.StatusNotFound)
	saved("self", 0, http.StatusNotFound)
	post(`{"block_id":"amount","row_index":0}`, http.StatusBadRequest)
	post(
		fmt.Sprintf(
			`{"run_id":%q,"result_id":%q,"block_id":"amount","row_index":0}`,
			savedID,
			liveID,
		),
		http.StatusBadRequest,
	)
	post(
		fmt.Sprintf(`{"run_id":%q,"block_id":"amount"}`, savedID),
		http.StatusBadRequest,
	)
	require.Contains(
		t,
		post(
			fmt.Sprintf(
				`{"run_id":%q,"block_id":"amount","row_index":0,"action":"filter","params":{"amount":0}}`,
				savedID,
			),
			http.StatusBadRequest,
		),
		"unknown_field",
	)

	exec("update reports set all_access = false where id = $1", target)
	saved("target", 0, http.StatusNotFound)
	exec("update reports set all_access = false where id = $1", report)
	saved("amount", 0, http.StatusNotFound)
	live(http.StatusNotFound)
	exec(
		"update reports set all_access = true, revision = revision + 1 where id = $1",
		report,
	)
	live(http.StatusNotFound)
	require.Contains(t, saved("amount", 0, http.StatusOK), wantAmount)
	exec(
		"update live_results set revision = revision + 1, expires_at = now() where id = $1",
		liveID,
	)
	live(http.StatusNotFound)
	exec(
		"update dashboard_versions set created_at = now() - interval '100 days' where run_id = $1",
		savedID,
	)
	saved("amount", 0, http.StatusNotFound)
}
