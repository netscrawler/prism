package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type viewWait struct {
	WaitID string    `json:"wait_id"`
	RunID  uuid.UUID `json:"run_id"`
	Status string    `json:"status"`
}

func acceptedView(t *testing.T, rec *httptest.ResponseRecorder) viewWait {
	t.Helper()
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())

	var reply viewWait

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	require.NotEmpty(t, reply.WaitID)
	require.Equal(t, "refreshing", reply.Status)

	return reply
}

func (f *webRunFixture) viewStatus(
	t *testing.T,
	base, token string,
	wait ...string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		base+"/view-status",
		nil,
	)
	req.Header.Set(httplib.Authorization, "Bearer "+token)

	for _, value := range wait {
		req.Header.Add(httplib.XViewWait, value)
	}

	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))

	return rec
}

func (f *webRunFixture) viewCount(t *testing.T) int {
	t.Helper()

	var n int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from runs where kind='view'").
			Scan(&n),
	)

	return n
}

func TestViewStatusDoesNotEnqueue(t *testing.T) {
	f := newWebRunFixture(t, 2)
	_, owner := f.account(t, auth.RoleViewer)
	_, viewer := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	other := f.report(t, "html", true, false)
	base := "/api/v1/reports/" + report.String()
	otherBase := "/api/v1/reports/" + other.String()
	exec := func(sql string, args ...any) {
		t.Helper()

		tag, err := f.pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
		require.Positive(t, tag.RowsAffected())
	}
	exec(
		`update reports set dsl = (dsl::jsonb || '{"live":{"enabled":true}}'::jsonb)::json
		where id in ($1,$2)`,
		report,
		other,
	)

	start := func(path, token string) viewWait {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			path+"/dashboards/out/live",
			strings.NewReader("{}"),
		)
		req.Header.Set(httplib.Authorization, "Bearer "+token)
		req.Header.Set(httplib.ContentType, "application/json")

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)

		return acceptedView(t, rec)
	}
	first, joined := start(base, owner), start(base, viewer)
	require.NotEqual(t, uuid.Nil, first.RunID)
	require.Equal(t, uuid.Nil, joined.RunID)
	require.NotEqual(t, first.WaitID, joined.WaitID)
	require.Equal(t, 1, f.viewCount(t))

	exec(
		`update live_results set expires_at=now() where run_id=$1`,
		first.RunID,
	)

	pending := f.viewStatus(t, base, viewer, joined.WaitID)
	require.Equal(t, http.StatusAccepted, pending.Code)
	require.JSONEq(
		t,
		fmt.Sprintf(`{"status":"refreshing","wait_id":%q}`, joined.WaitID),
		pending.Body.String(),
	)

	for _, rec := range []*httptest.ResponseRecorder{
		f.viewStatus(t, base, viewer),
		f.viewStatus(t, base, viewer, joined.WaitID+"!"),
		f.viewStatus(t, base, viewer, joined.WaitID, joined.WaitID),
		f.viewStatus(t, base, viewer, first.WaitID),
		f.viewStatus(t, otherBase, viewer, joined.WaitID),
	} {
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"error":"not_found"`)
	}

	checkError := func(wait string, status int, code string) {
		t.Helper()

		before := f.viewCount(t)
		for range 2 {
			rec := f.viewStatus(t, base, viewer, wait)
			require.Equal(t, status, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"error":"`+code+`"`)
			require.NotContains(t, rec.Body.String(), "private failure")
		}

		require.Equal(t, before, f.viewCount(t))
	}

	replacement := start(otherBase, owner)

	checkError(joined.WaitID, http.StatusConflict, "view_superseded")
	require.Equal(
		t,
		http.StatusAccepted,
		f.viewStatus(t, otherBase, owner, replacement.WaitID).Code,
	)

	running := start(base, viewer)
	exec(
		`update runs set state='running', view_cancel_requested_at=now() where id=$1`,
		running.RunID,
	)
	checkError(running.WaitID, http.StatusConflict, "view_superseded")

	failed := start(base, viewer)
	exec(
		`update runs set state='failed',error_message='private failure' where id=$1`,
		failed.RunID,
	)
	checkError(failed.WaitID, http.StatusConflict, "view_failed")

	ready := start(base, viewer)

	checkError(failed.WaitID, http.StatusConflict, "view_failed")
	exec(`update runs set state='succeeded' where id=$1`, ready.RunID)
	exec(
		`update live_results set state='succeeded' where run_id=$1`,
		ready.RunID,
	)

	rec := f.viewStatus(t, base, viewer, ready.WaitID)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"no_data":true`)
	require.Contains(t, rec.Body.String(), `"cached":false`)
	require.Contains(t, rec.Body.String(), `"generated_at":`)
	exec(`update reports set revision=revision+1 where id=$1`, report)
	checkError(
		ready.WaitID,
		http.StatusConflict,
		"view_revision_changed",
	)
	exec(`update reports set everyone_mask=0 where id=$1`, report)
	checkError(ready.WaitID, http.StatusNotFound, "not_found")
	exec(
		`update reports set everyone_mask=7, revision=revision-1 where id=$1`,
		report,
	)
	exec(
		`update live_results set expires_at=now() where run_id=$1`,
		ready.RunID,
	)
	checkError(ready.WaitID, http.StatusGone, "view_expired")
	exec(`delete from live_results where run_id=$1`, ready.RunID)
	checkError(ready.WaitID, http.StatusNotFound, "not_found")
	require.Equal(t, 5, f.viewCount(t))

	// При одном использовании у каждого автора отдельный расчёт даже с одинаковыми фильтрами.
	exec(`update reports set everyone_mask=2 where id=$1`, report)

	private := start(base, viewer)
	repeat := start(base, viewer)
	independent := start(base, owner)

	require.NotEqual(t, uuid.Nil, private.RunID)
	require.Equal(t, private.RunID, repeat.RunID)
	require.NotEqual(t, uuid.Nil, independent.RunID)
	require.NotEqual(t, private.RunID, independent.RunID)
	require.Equal(t, 7, f.viewCount(t))
	checkError(independent.WaitID, http.StatusNotFound, "not_found")
	t.Run("options", checkOptionsStatus)
}

func checkOptionsStatus(t *testing.T) {
	f := newWebRunFixture(t, 2)
	base := optionsReportPath(t, f)

	var (
		accounts [2]uuid.UUID
		tokens   [2]string
		replies  [2]*httptest.ResponseRecorder
		group    sync.WaitGroup
	)

	for i := range tokens {
		accounts[i], tokens[i] = f.account(t, auth.RoleViewer)

		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			base+"/params/region/options",
			nil,
		)
		req.Header.Set(httplib.Authorization, "Bearer "+tokens[i])

		replies[i] = httptest.NewRecorder()
		group.Go(func() { f.mux.ServeHTTP(replies[i], req) })
	}

	group.Wait()

	waits := [2]viewWait{
		acceptedView(t, replies[0]),
		acceptedView(t, replies[1]),
	}
	require.NotEqual(t, waits[0].WaitID, waits[1].WaitID)
	require.Equal(t, 1, f.viewCount(t))

	var author, runID uuid.UUID

	require.NoError(t, f.pool.QueryRow(t.Context(),
		"select author_id,id from runs where kind='view'",
	).Scan(&author, &runID))
	require.Contains(t, accounts, author)

	for i, w := range waits {
		if accounts[i] == author {
			require.Equal(t, runID, w.RunID)
		} else {
			require.NotContains(t, replies[i].Body.String(), "run_id")
		}

		require.Equal(
			t,
			http.StatusNotFound,
			f.viewStatus(t, base, tokens[1-i], w.WaitID).Code,
		)
		require.Equal(
			t,
			http.StatusAccepted,
			f.viewStatus(t, base, tokens[i], w.WaitID).Code,
		)
	}

	startTestPreviewExecutor(t, f, store.RunSnapshots{})
	require.Eventually(t, func() bool {
		var ok bool

		err := f.pool.QueryRow(t.Context(),
			"select state='succeeded' from live_results",
		).Scan(&ok)

		return err == nil && ok
	}, 10*time.Second, 50*time.Millisecond)

	for i, w := range waits {
		rec := f.viewStatus(t, base, tokens[i], w.WaitID)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"values":["Moscow","Omsk"]}`, rec.Body.String())
	}

	var fileID uuid.UUID

	require.NoError(t, f.pool.QueryRow(t.Context(),
		"select artifact_id from live_results where run_id=$1", runID,
	).Scan(&fileID))
	require.NoError(t, os.Remove(filepath.Join(
		f.artifactPath, "artifacts", runID.String(), fileID.String(),
	)))

	missing := f.viewStatus(t, base, tokens[0], waits[0].WaitID)
	require.Equal(t, http.StatusGone, missing.Code)
	require.Contains(t, missing.Body.String(), `"error":"result_unavailable"`)

	_, err := f.pool.Exec(t.Context(),
		"update artifacts set expires_at=now() where run_id=$1", runID,
	)
	require.NoError(t, err)

	expired := f.viewStatus(t, base, tokens[0], waits[0].WaitID)
	require.Equal(t, http.StatusGone, expired.Code)
	require.Contains(t, expired.Body.String(), `"error":"view_expired"`)
	require.Equal(t, 1, f.viewCount(t))
}
