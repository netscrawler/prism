package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPersonalHome(t *testing.T) {
	t.Parallel()

	const (
		home  = "/api/v1/home"
		visit = home + "/visits"
		pin   = home + "/pin"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	hash, err := auth.HashPassword("test-viewer-password")
	require.NoError(t, err)

	login := func(name string, restricted bool) authClient {
		t.Helper()

		_, insertErr := pool.Exec(
			ctx,
			`insert into accounts(id,login,source,role,password_hash,must_change_password)
			values($1,$2,'local','viewer',$3,$4)`,
			uuid.New(),
			name,
			hash,
			restricted,
		)
		require.NoError(t, insertErr)

		rec := call(
			authClient{},
			http.MethodPost,
			"login",
			fmt.Sprintf(`{"login":%q,"password":"test-viewer-password"}`, name),
			http.StatusOK,
		)

		var me dto.MeResponse

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		require.NotNil(t, me.CSRFToken)

		return authClient{
			cookie: rec.Result().Cookies()[0],
			csrf:   *me.CSRFToken,
		}
	}

	first := login("first", false)
	second := login("second", false)
	restricted := login("restricted", true)
	id := uuid.NewString()

	_, err = pool.Exec(
		ctx,
		`insert into reports(id,name,dsl,active,everyone_mask)
		values ($1,'sales','{"title":"Sales","nodes":[{"id":"chart","component":"snk.report","properties":{"title":"Chart","formats":["html"]}}]}',true,3)`,
		id,
	)
	require.NoError(t, err)

	reportID := `{"report_id":"` + id + `"`
	target := reportID + `,"node_id":"chart"`
	open, save := target+`}`, target+`,"pinned":true}`

	call(restricted, http.MethodGet, home, "", http.StatusForbidden)

	for _, c := range []authClient{restricted, {cookie: first.cookie}} {
		call(c, http.MethodPost, visit, open, http.StatusForbidden)
		call(c, http.MethodPut, pin, save, http.StatusForbidden)
	}

	for _, body := range []string{
		`{}`, `{"report_id":"bad"}`, target + `,"account_id":"other"}`, save,
		reportID + `,"node_id":null}`, reportID + `,"node_id":""}`, reportID + `,"node_id":"../bad"}`,
	} {
		call(first, http.MethodPost, visit, body, http.StatusBadRequest)
	}

	call(first, http.MethodPut, pin, open, http.StatusBadRequest)
	call(
		first,
		http.MethodPut,
		pin,
		target+`,"pinned":null}`,
		http.StatusBadRequest,
	)

	for _, c := range []authClient{first, second} {
		call(c, http.MethodPost, visit, open, http.StatusNoContent)
	}

	issued := call(
		first,
		http.MethodPost,
		"tokens",
		`{"name":"home"}`,
		http.StatusCreated,
	)

	var token dto.CreatedToken

	require.NoError(t, json.Unmarshal(issued.Body.Bytes(), &token))

	bearer := authClient{bearer: token.Value}
	call(bearer, http.MethodPut, pin, save, http.StatusNoContent)

	get := func(c authClient) string {
		t.Helper()

		rec := call(c, http.MethodGet, home, "", http.StatusOK)
		validateOpenAPIResponse(t, "GET "+home, rec)
		require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))

		return rec.Body.String()
	}
	tile := target + `,"title":"Chart","report_title":"Sales","pinned":`
	pinned := tile + `true}`
	require.JSONEq(
		t,
		`{"pinned":[`+pinned+`],"recent":[`+pinned+`]}`,
		get(first),
	)
	require.JSONEq(t, `{"pinned":[],"recent":[`+tile+`false}]}`, get(second))
	call(
		first,
		http.MethodPut,
		pin,
		target+`,"pinned":false}`,
		http.StatusNoContent,
	)
	require.JSONEq(t, get(second), get(first))
	call(bearer, http.MethodPost, visit, reportID+`}`, http.StatusNoContent)
	require.JSONEq(t, get(first), get(bearer))
	require.NotContains(t, get(second), `"title":"Sales"`)

	_, err = pool.Exec(
		ctx,
		"update reports set everyone_mask=0 where id=$1",
		id,
	)
	require.NoError(t, err)
	require.JSONEq(t, `{"pinned":[],"recent":[]}`, get(first))

	for _, report := range []string{id, uuid.NewString()} {
		body := `{"report_id":"` + report + `","node_id":"chart"`
		for _, rec := range []string{
			call(first, http.MethodPost, visit, body+`}`, http.StatusNotFound).Body.String(),
			call(first, http.MethodPut, pin, body+`,"pinned":true}`, http.StatusNotFound).Body.String(),
		} {
			require.Contains(t, rec, `"error":"not_found"`)
			require.NotContains(t, rec, report)
		}
	}
}
