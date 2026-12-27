package tests

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/secret"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresEditorSourceUse(t *testing.T) {
	f, snapshots := newPreviewFixture(t)
	editor, token := f.account(t, auth.RoleEditor)
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: editor, Role: auth.RoleEditor},
	)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: editor, Login: "editor", Method: audit.MethodToken},
	)

	q := sqlcgen.New(f.pool)
	writer := service.NewReportWriter(f.pool, slog.New(slog.DiscardHandler))
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	snapshots.Secrets = store.NewSecretStore(f.pool, key)

	created, err := service.NewSecretWriter(f.pool, key).
		Create(ctx, "billing", "example.test", "private-value")
	require.NoError(t, err)

	_, err = f.pool.Exec(
		ctx,
		`update source_access set owner_id=(select owner_id from source_access where name='web'),everyone_mask=2 where name='billing'`,
	)
	require.NoError(t, err)

	dictionaries := func() map[string]json.RawMessage {
		t.Helper()

		rec := readTestPreview(f, token, "/api/v1/dictionaries")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private-value")
		require.NotContains(t, rec.Body.String(), "example.test")

		var result map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))

		return result
	}
	fields := dictionaries()
	require.JSONEq(
		t,
		`{"billing":"`+uuid.UUID(created.ID.Bytes).String()+`"}`,
		string(fields["secret_ids"]),
	)
	require.JSONEq(t, `{"web":["billing"]}`, string(fields["http_secrets"]))

	const raw = `{"schema_version":2,"name":"Sales","title":"Sales","evaluation":"true","nodes":[
        {"id":"data","component":"src.http","connection":"web","properties":{"secret":"billing"}},
        {"id":"output","component":"snk.report","inputs":["data"],"properties":{"title":"Sales","formats":["csv"],
        "layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"data"}]}]}}}]}`

	input := service.ReportInput{DSL: []byte(raw)}
	copyInput := service.ReportInput{
		DSL: []byte(strings.Replace(raw, "Sales", "Copy", 1)),
	}
	saved, err := writer.Create(ctx, input)
	require.NoError(t, err)

	_, err = writer.Create(ctx, copyInput)
	require.NoError(t, err)

	id := uuid.UUID(saved.ID.Bytes)

	denied := func(err error, codes ...string) {
		t.Helper()

		var invalid *service.ReportValidationError

		require.ErrorAs(t, err, &invalid)
		require.Len(t, invalid.Result.Fields, len(codes))

		for i, code := range codes {
			require.Equal(t, code, invalid.Result.Fields[i].Code)
		}
	}

	direct := strings.Replace(
		raw,
		`"connection":"web","properties":{`,
		`"properties":{"card_uuid":"https://other.test/",`,
		1,
	)
	denied(
		writer.ValidateCreate(ctx, service.ReportInput{DSL: []byte(direct)}),
		"secret_host_conflict",
	)

	body := `{"mode":"preview","node_id":"data","dsl":` + raw + "}"
	preview := postTestPreview(f, token, "preview-before-revoke", body)
	require.Equal(t, http.StatusAccepted, preview.Code, preview.Body.String())

	run := sqlcgen.Run{Kind: "preview", AuthorID: pg(editor)}
	require.NoError(
		t,
		f.pool.QueryRow(ctx, "select snapshot from runs where id=$1", acceptedRunID(t, preview)).
			Scan(&run.Snapshot),
	)

	_, err = f.pool.Exec(
		ctx,
		"update source_access set everyone_mask=1 where name='billing'",
	)
	require.NoError(t, err)
	denied(writer.ValidateCreate(ctx, input), "secret_not_found")

	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = f.pool.Exec(ctx, "update source_access set everyone_mask=0")
	require.NoError(t, err)

	fields = dictionaries()
	require.JSONEq(t, "[]", string(fields["connections"]))
	require.JSONEq(t, "[]", string(fields["secrets"]))
	require.JSONEq(t, "{}", string(fields["secret_ids"]))
	require.JSONEq(t, "{}", string(fields["http_secrets"]))

	_, err = writer.Create(
		ctx,
		service.ReportInput{
			DSL: []byte(strings.Replace(raw, "Sales", "Rejected", 1)),
		},
	)
	denied(err, "connection_not_found", "secret_not_found")

	_, err = writer.Update(ctx, id, saved.Revision, input)
	denied(err, "connection_not_found", "secret_not_found")

	_, err = writer.Rollback(ctx, id, saved.Revision, 1, nil)
	denied(err, "connection_not_found", "secret_not_found")

	blocked := postTestPreview(f, token, "preview-after-revoke", body)
	require.Equal(
		t,
		http.StatusUnprocessableEntity,
		blocked.Code,
		blocked.Body.String(),
	)
	require.Contains(t, blocked.Body.String(), "connection_not_found")

	draft := f.draft(
		t,
		token,
		"draft-after-revoke",
		`{"mode":"test","dsl":`+raw+"}",
		http.StatusUnprocessableEntity,
		"",
	)
	require.Contains(t, draft.Body.String(), "secret_not_found")

	viewer, viewerToken := f.account(t, auth.RoleViewer)

	_, err = f.pool.Exec(
		ctx,
		`update reports set active=true,everyone_mask=3,dsl=jsonb_set(dsl::jsonb,'{active}','true')::json where id=$1`,
		id,
	)
	require.NoError(t, err)

	f.request(
		t,
		id,
		viewerToken,
		"saved-after-revoke",
		`{"mode":"file","report_revision":1}`,
		http.StatusNotFound,
		"not_found",
	)

	admin, _ := f.account(t, auth.RoleAdmin)
	manager := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: admin, Role: auth.RoleAdmin},
	)

	manager = audit.WithActor(
		manager,
		audit.Actor{ID: admin, Login: "manager", Method: audit.MethodToken},
	)
	saved, err = writer.Update(
		manager,
		id,
		saved.Revision,
		service.ReportInput{
			DSL: []byte(
				strings.Replace(
					raw,
					`"title":"Sales"`,
					`"title":"Sales","active":true`,
					1,
				),
			),
		},
	)
	require.NoError(t, err)

	accepted := f.request(
		t,
		id,
		viewerToken,
		"saved-after-resave",
		`{"mode":"file","report_revision":2}`,
		http.StatusAccepted,
		"",
	)
	savedRun := sqlcgen.Run{
		Kind:           "web",
		ReportID:       saved.ID,
		ReportRevision: &saved.Revision,
		AuthorID:       pg(viewer),
	}
	require.NoError(
		t,
		f.pool.QueryRow(ctx, "select snapshot from runs where id=$1", acceptedRunID(t, accepted)).
			Scan(&savedRun.Snapshot),
	)

	loaded, err := snapshots.Load(ctx, q, savedRun, service.AuthorizeRunAuthor)
	require.NoError(t, err)
	require.Contains(t, loaded.Graph.Secrets, "billing")
	require.Len(t, loaded.Graph.Connections, 1)
}
