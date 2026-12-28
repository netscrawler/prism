package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/dataset"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	consumersPath      = "/consumers"
	archiveDatasetPath = "/archive"
	emptyConsumers     = `{"items":[],"total":0}`
)

func datasetFrom(source string) string {
	nodes := fmt.Sprintf(
		`{"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders","version":1}},
 {"id":"copy","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders","version":1}}`,
		strings.TrimPrefix(source, datasetPath+"/"),
	)

	return strings.Replace(initialDataset, datasetSource, nodes, 1)
}

func TestPostgresDatasetConsumers(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	a, tag := f.publishedDataset(t, owner, conn)
	id := strings.TrimPrefix(a, datasetPath+"/")
	list := a + consumersPath
	f.call(t, other, http.MethodGet, list, "", "", 404)
	f.call(t, owner, http.MethodGet, list+"?q=bad", "", "", 400)

	operations := []struct{ method, path string }{
		{http.MethodPost, a + archiveDatasetPath},
		{http.MethodDelete, a},
	}
	for _, op := range operations {
		f.call(t, other, op.method, op.path, "", "", 404)
		f.call(t, owner, op.method, op.path, "", "", 428)
		f.call(
			t,
			owner,
			op.method,
			op.path,
			"",
			httplib.ETag("dataset", id, 1),
			409,
		)
	}

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) values($1,'use')`,
		id,
	)
	require.NoError(t, err)
	f.call(t, other, http.MethodGet, list, "", "", 403)

	child, ct := f.createDataset(t, other, datasetFrom(a))
	pub := f.call(t, other, http.MethodPost, child+"/publish", "", ct, 200)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='edit'`)
	require.NoError(t, err)

	rec := f.call(t, other, http.MethodGet, list+"?limit=1", "", "", 200)
	validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}/consumers", rec)

	childID := strings.TrimPrefix(child, datasetPath+"/")
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"kind":"dataset","id":%q,"name":"Sales","href":"/datasets/%s"}],"total":1}`,
			childID,
			childID,
		),
		rec.Body.String(),
	)
	require.JSONEq(
		t,
		`{"items":[],"total":1}`,
		f.call(
			t,
			other,
			http.MethodGet,
			list+"?offset=1",
			"",
			"",
			200,
		).Body.String(),
	)
	require.JSONEq(
		t,
		emptyConsumers,
		f.call(t, owner, http.MethodGet, list, "", "", 200).Body.String(),
	)

	for _, op := range operations {
		f.call(t, other, op.method, op.path, "", tag, 403)

		conflict := f.call(t, owner, op.method, op.path, "", tag, 409)
		require.Contains(t, conflict.Body.String(), "dataset_in_use")
		require.NotContains(t, conflict.Body.String(), childID)
	}

	f.call(
		t,
		other,
		http.MethodDelete,
		child,
		"",
		pub.Header().Get(httplib.HeaderETag),
		204,
	)

	archived := f.call(
		t,
		owner,
		http.MethodPost,
		a+archiveDatasetPath,
		"",
		tag,
		204,
	)
	next := archived.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, next)
	require.NotEqual(t, tag, next)
	require.JSONEq(
		t,
		emptyConsumers,
		f.call(
			t,
			owner,
			http.MethodGet,
			datasetPath,
			"",
			"",
			200,
		).Body.String(),
	)
	f.call(t, owner, http.MethodPost, datasetPath, datasetFrom(a), "", 422)
	f.call(t, owner, http.MethodDelete, a, "", tag, 409)
	f.call(t, owner, http.MethodDelete, a, "", next, 204)
	f.call(t, owner, http.MethodDelete, a, "", next, 404)

	var events int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), `select count(*) from audit_events where object_key=$1
 and action in ('dataset.archive','dataset.delete') and result='success'`, id).
			Scan(&events),
	)
	require.Equal(t, 2, events)
}

func TestPostgresDatasetPinnedConsumers(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	a, tag := f.publishedDataset(t, owner, conn)
	b, bt := f.createDataset(t, owner, datasetFrom(a))
	post := func(path, body, etag string, status int) string {
		t.Helper()

		return f.call(t, owner, http.MethodPost, path, body, etag, status).
			Header().
			Get(httplib.HeaderETag)
	}

	bt = post(b+"/publish", "", bt, 200)

	c, ct := f.createDataset(t, owner, datasetFrom(b))

	ct = post(c+"/publish", "", ct, 200)
	bt = f.call(t, owner, http.MethodPut, b+"/draft", initialDataset, bt, 204).
		Header().
		Get(httplib.HeaderETag)
	f.call(
		t,
		owner,
		http.MethodPut,
		b+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)
	post(a+archiveDatasetPath, "", tag, 409)

	bt = post(b+"/publish", "", bt, 200)
	post(a+archiveDatasetPath, "", tag, 409)
	post(c+archiveDatasetPath, "", ct, 204)
	require.JSONEq(
		t,
		emptyConsumers,
		f.call(
			t,
			owner,
			http.MethodGet,
			a+consumersPath,
			"",
			"",
			200,
		).Body.String(),
	)

	bt = post(b+"/rollback", firstVersion, bt, 200)
	post(a+archiveDatasetPath, "", tag, 409)
	post(b+archiveDatasetPath, "", bt, 204)
	post(a+archiveDatasetPath, "", tag, 204)
}

func TestPostgresDatasetArchiveRace(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)
	a, tag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	b, bt := f.createDataset(t, owner, datasetFrom(a))
	codes := f.concurrentDatasetPosts(
		t,
		a+archiveDatasetPath,
		tag,
		owner,
		b+"/publish",
		bt,
		admin,
	)

	if codes[0] == 200 || codes[1] == 200 {
		require.ElementsMatch(t, []int{200, 409}, codes)
	} else {
		require.ElementsMatch(t, []int{204, 422}, codes)
	}
}

func TestPostgresDatasetReportLinks(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	source, tag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	ctx := t.Context()
	id := strings.TrimPrefix(source, datasetPath+"/")
	report := uuid.New()
	_, err := f.pool.Exec(
		ctx,
		`insert into reports(id,name,dsl,active,everyone_mask) values($1,'Revenue','{}',true,1)`,
		report,
	)
	require.NoError(t, err)
	require.NoError(t, db.ExecTx(ctx, f.pool, func(q *sqlcgen.Queries) error {
		refs := []dataset.Source{{ID: uuid.MustParse(id)}}
		for _, kind := range []string{"report", "dashboard"} {
			if replaceErr := store.ReplaceDatasetSources(
				ctx,
				q,
				kind,
				report,
				refs,
			); replaceErr != nil {
				return replaceErr
			}
		}

		return nil
	}))

	list := func() string {
		t.Helper()

		return f.call(
			t,
			owner,
			http.MethodGet,
			source+consumersPath+"?limit=1",
			"",
			"",
			200,
		).Body.String()
	}
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"kind":"report","id":"%[1]s","name":"Revenue","href":"/reports/%[1]s"}],"total":1}`,
			report,
		),
		list(),
	)

	_, err = f.pool.Exec(
		ctx,
		`update reports set everyone_mask=0 where id=$1`,
		report,
	)
	require.NoError(t, err)
	require.JSONEq(t, emptyConsumers, list())

	// Скрытый Revenue сортируется перед Sales и не должен занимать место на странице.
	child, childTag := f.createDataset(t, owner, datasetFrom(source))
	f.call(t, owner, http.MethodPost, child+"/publish", "", childTag, 200)

	childID := strings.TrimPrefix(child, datasetPath+"/")
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"kind":"dataset","id":"%[1]s","name":"Sales","href":"/datasets/%[1]s"}],"total":1}`,
			childID,
		),
		list(),
	)
	f.call(t, owner, http.MethodDelete, source, "", tag, 409)
}
