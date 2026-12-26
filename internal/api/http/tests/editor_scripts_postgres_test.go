package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/api/http/handlers"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresEditorScriptUse(t *testing.T) {
	f := newWebRunFixture(t, 3)
	owner, _ := f.account(t, auth.RoleAdmin)
	editor, token := f.account(t, auth.RoleEditor)
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: editor, Role: auth.RoleEditor},
	)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: editor, Login: "editor", Method: audit.MethodToken},
	)

	log := slog.New(slog.DiscardHandler)
	writer := service.NewReportWriter(f.pool, log)
	handler := handlers.NewEditorContractsHandler(sqlcgen.New(f.pool), log)
	dictionaries := func() map[string]json.RawMessage {
		t.Helper()

		w := httptest.NewRecorder()
		handler.Dictionaries(
			w,
			httptest.NewRequestWithContext(
				ctx,
				http.MethodGet,
				"/api/v1/dictionaries",
				http.NoBody,
			),
		)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "private_marker")

		var fields map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &fields))

		return fields
	}

	_, err := f.pool.Exec(ctx, `
		with s as (insert into lua_scripts(name, public_id, script)
		    values ('Library', $1,'return {data={{private_marker=1}}}') returning id)
		insert into script_access(script_id, creator_id, owner_id, everyone_mask)
		select id,$2,$2,2 from s`, uuid.New(), owner)
	require.NoError(t, err)

	fields := dictionaries()
	require.JSONEq(t, `["Library"]`, string(fields["scripts"]))
	require.JSONEq(
		t,
		`{"Library":{"view":false,"use":true,"edit":false,"manage":false}}`,
		string(fields["script_actions"]),
	)

	const raw = `{"schema_version":2,"name":"Sales","title":"Sales","evaluation":"true","nodes":[
		{"id":"source","component":"src.http","properties":{"card_uuid":"https://example.test/data"}},
		{"id":"data","component":"xf.lua","inputs":["source"],"properties":{"outputs":[{"name":"data"}],"script_name":"Library"}},
		{"id":"output","component":"snk.report","inputs":["data"],"properties":{"title":"Sales","formats":["csv"],
		 "layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"data"}]}]}}}]}`

	input := service.ReportInput{DSL: []byte(raw)}
	require.NoError(t, writer.ValidateCreate(ctx, input))

	saved, err := writer.Create(ctx, input)
	require.NoError(t, err)

	id := uuid.UUID(saved.ID.Bytes)

	_, err = f.pool.Exec(
		ctx,
		"update script_access set everyone_mask=1, revision=revision+1",
	)
	require.NoError(t, err)

	fields = dictionaries()
	require.JSONEq(t, "[]", string(fields["scripts"]))
	require.JSONEq(t, "{}", string(fields["script_actions"]))

	denied := func(err error) {
		t.Helper()

		var invalid *service.ReportValidationError

		require.ErrorAs(t, err, &invalid)
		require.Len(t, invalid.Result.Fields, 1)
		require.Equal(t, "script_not_found", invalid.Result.Fields[0].Code)
		require.Equal(
			t,
			"/nodes/1/properties/script_name",
			invalid.Result.Fields[0].Path,
		)
	}
	denied(writer.ValidateCreate(ctx, input))

	_, err = writer.Create(ctx, input)
	denied(err)

	_, err = writer.Update(ctx, id, saved.Revision, input)
	denied(err)

	_, err = writer.Rollback(ctx, id, saved.Revision, 1, nil)
	denied(err)

	preview := postTestPreview(
		f,
		token,
		"preview-hidden-script",
		`{"mode":"preview","node_id":"data","dsl":`+raw+"}",
	)
	require.Equal(
		t,
		http.StatusUnprocessableEntity,
		preview.Code,
		preview.Body.String(),
	)
	require.Contains(t, preview.Body.String(), "script_not_found")
	require.NotContains(t, preview.Body.String(), "private_marker")

	draft := f.draft(
		t, token, "draft-hidden-script", `{"mode":"test","dsl":`+raw+"}",
		http.StatusUnprocessableEntity, "",
	)
	require.Contains(t, draft.Body.String(), "script_not_found")

	var count int

	require.NoError(
		t,
		f.pool.QueryRow(ctx, "select count(*) from runs").Scan(&count),
	)
	require.Zero(t, count)

	branch := postTestPreview(
		f, token, "preview-outside-script",
		`{"mode":"preview","scope":"branch","node_id":"source","dsl":`+raw+"}",
	)
	require.Equal(t, http.StatusAccepted, branch.Code, branch.Body.String())

	_, err = f.pool.Exec(
		ctx,
		"update script_access set everyone_mask=0, revision=revision+1",
	)
	require.NoError(t, err)

	_, viewer := f.account(t, auth.RoleViewer)

	_, err = f.pool.Exec(ctx, `
		update reports set active=true, everyone_mask=3,
			dsl=jsonb_set(dsl::jsonb, '{active}', 'true')::json
		where id=$1`, id)
	require.NoError(t, err)

	accepted := f.request(
		t,
		id,
		viewer,
		"saved-hidden-script",
		`{"mode":"file","report_revision":1}`,
		http.StatusAccepted,
		"",
	)
	require.NotContains(t, accepted.Body.String(), "private_marker")

	var loaded bool

	require.NoError(
		t,
		f.pool.QueryRow(ctx, "select snapshot->'scripts' ? 'Library' from runs where id=$1", acceptedRunID(t, accepted)).
			Scan(&loaded),
	)
	require.True(t, loaded)
}
