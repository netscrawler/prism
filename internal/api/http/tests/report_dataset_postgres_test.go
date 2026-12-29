package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportDatasetExtraction(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleEditor)
	report := f.call(
		t,
		owner,
		http.MethodPost,
		"/api/v1/reports",
		reportWriteBody,
		"",
		201,
	)
	path := report.Header().Get(httplib.Location)
	tag := report.Header().Get(httplib.HeaderETag)

	const selection = `{"name":"Sales","nodes":["data"],"outputs":[{"node":"data","table":"data","columns":[{"name":"id","type":"integer"}]}]}`

	draft := f.call(
		t,
		owner,
		http.MethodPost,
		path+"/datasets",
		selection,
		tag,
		201,
	)
	validateOpenAPIResponse(t, "POST /api/v1/reports/{id}/datasets", draft)

	var created struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(draft.Body.Bytes(), &created))
	require.NotEqual(t, uuid.Nil, created.ID)
	f.call(
		t,
		owner,
		http.MethodPost,
		datasetPath+"/"+created.ID.String()+"/publish",
		"",
		draft.Header().Get(httplib.HeaderETag),
		200,
	)

	extract := fmt.Sprintf(`{"nodes":["data"],"dataset_id":%q}`, created.ID)
	_, err := f.pool.Exec(
		t.Context(),
		"update reports set everyone_mask=2,active=true",
	)
	require.NoError(t, err)

	for suffix, body := range map[string]string{"/datasets": selection, "/extract-dataset": extract} {
		f.call(t, owner, http.MethodPost, path+suffix, body, "", 428)
		f.call(
			t,
			owner,
			http.MethodPost,
			path+suffix,
			`{"unknown":true}`,
			tag,
			400,
		)
		f.call(t, owner, http.MethodPost, path+suffix, `{}`, tag, 422)
		f.call(t, other, http.MethodPost, path+suffix, body, tag, 403)
	}

	updated := f.call(
		t,
		owner,
		http.MethodPost,
		path+"/extract-dataset",
		extract,
		tag,
		200,
	)
	validateOpenAPIResponse(
		t,
		"POST /api/v1/reports/{id}/extract-dataset",
		updated,
	)
	require.NotEqual(t, tag, updated.Header().Get(httplib.HeaderETag))
	require.Contains(t, updated.Body.String(), `"component":"src.dataset"`)
	f.call(t, owner, http.MethodPost, path+"/datasets", selection, tag, 409)
	f.call(
		t,
		owner,
		http.MethodPost,
		path+"/extract-dataset",
		extract,
		tag,
		409,
	)
}
