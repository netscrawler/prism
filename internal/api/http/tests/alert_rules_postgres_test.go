package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/alert"
	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

const (
	alertRulesPath = "/alert-rules"
)

func TestPostgresAlertRulesLifecycle(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	makeRuleAdmin(t, &f)

	recipient, recipientPath, recipientETag := alertTestRecipient(t, f)
	input := alert.RuleInput{
		Name:      "Ops failure",
		Enabled:   new(true),
		Scope:     alert.Scope{Kind: "all"},
		Recipient: recipient,
		Events:    []string{"failed", "recovered"},
	}
	body := alertInputJSON(t, input)
	reader := f

	reader.actor.Role = auth.RoleEditor
	reader.actor.Permissions = auth.EffectivePermissions(auth.RoleEditor, nil)
	reader.call(t, http.MethodGet, alertRulesPath, "", "", http.StatusOK)
	reader.call(
		t,
		http.MethodPost,
		alertRulesPath,
		body,
		"",
		http.StatusForbidden,
	)

	created := f.call(
		t,
		http.MethodPost,
		alertRulesPath,
		body,
		"",
		http.StatusCreated,
	)
	path, etag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)

	var rule alert.Rule

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &rule))
	require.Equal(t, alertRulesPath+"/"+rule.ID.String(), path)
	require.EqualValues(t, 1, rule.Revision)
	require.EqualValues(t, 15, rule.CooldownMinutes)
	require.Equal(t, recipient, rule.Recipient)
	require.Equal(t, alert.Scope{Kind: "all", IDs: []uuid.UUID{}}, rule.Scope)

	detail := reader.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.Equal(t, etag, detail.Header().Get(httplib.HeaderETag))
	require.JSONEq(t, created.Body.String(), detail.Body.String())

	for _, route := range []string{path, alertRulesPath, recipientPath, "/recipients?purpose=use"} {
		result := f.call(t, http.MethodGet, route, "", "", http.StatusOK)
		require.Contains(t, result.Body.String(), `"reason":"channel_disabled"`)
		require.Contains(
			t,
			result.Body.String(),
			`"recipient_id":"`+recipient.String()+`"`,
		)
	}

	_, setupErr := f.pool.Exec(
		t.Context(),
		`insert into integration_settings(channel,active,pending)
		values ('smtp','{"enabled":true}','{"enabled":false}')`,
	)
	require.NoError(t, setupErr)
	require.NotContains(
		t,
		f.call(t, http.MethodGet, path, "", "", http.StatusOK).Body.String(),
		"delivery_issue",
	)
	f.call(t, http.MethodPost, alertRulesPath, body, "", http.StatusConflict)

	group := uuid.New()
	_, err := f.pool.Exec(t.Context(), `
		insert into access_groups (id, name, name_norm) values ($1, 'Ops', 'ops')
	`, group)
	require.NoError(t, err)

	input.Name, input.Scope = "Ops group", alert.Scope{
		Kind: "groups",
		IDs:  []uuid.UUID{group},
	}
	input.Enabled, input.CooldownMinutes = new(false), new(int32(1440))
	input.Events = []string{"interrupted"}
	body = alertInputJSON(t, input)
	f.call(t, http.MethodPut, path, body, "", http.StatusPreconditionRequired)

	updated := f.call(t, http.MethodPut, path, body, etag, http.StatusOK)
	nextETag := updated.Header().Get(httplib.HeaderETag)
	require.NotEqual(t, etag, nextETag)

	rule = alert.Rule{}
	require.NoError(t, json.Unmarshal(updated.Body.Bytes(), &rule))
	require.EqualValues(t, 2, rule.Revision)
	require.False(t, rule.Enabled)
	require.EqualValues(t, 1440, rule.CooldownMinutes)
	require.Equal(t, input.Scope, rule.Scope)

	stale := f.call(t, http.MethodPut, path, body, etag, http.StatusConflict)
	require.Equal(t, nextETag, stale.Header().Get(httplib.HeaderETag))
	require.Contains(t, stale.Body.String(), `"error":"version_conflict"`)

	list := reader.call(
		t,
		http.MethodGet,
		alertRulesPath+"?q=OPS&enabled=false&limit=1",
		"",
		"",
		http.StatusOK,
	)

	var page httplib.List[alert.Rule]

	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &page))
	require.Equal(
		t,
		httplib.List[alert.Rule]{Items: []alert.Rule{rule}, Total: 1},
		page,
	)

	empty := f.call(
		t,
		http.MethodGet,
		alertRulesPath+"?enabled=false&offset=1",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[],"total":1}`, empty.Body.String())

	recipientDetail := f.call(
		t,
		http.MethodGet,
		recipientPath,
		"",
		"",
		http.StatusOK,
	)

	var linked struct {
		Usage shareddelivery.Usage `json:"usages"`
	}

	require.NoError(t, json.Unmarshal(recipientDetail.Body.Bytes(), &linked))
	require.Equal(t, []uuid.UUID{rule.ID}, linked.Usage.AlertRuleIDs)
	require.Equal(t, []shareddelivery.AlertRuleRef{
		{ID: rule.ID, Name: input.Name, Enabled: false},
	}, linked.Usage.AlertRules)
	require.False(t, linked.Usage.Incomplete)

	deletion := f.call(
		t,
		http.MethodDelete,
		recipientPath,
		"",
		recipientETag,
		http.StatusConflict,
	)
	smb := `{"name":"inbox","type":"smb","remote_path":"alerts"}`
	change := f.call(
		t,
		http.MethodPut,
		recipientPath,
		smb,
		recipientETag,
		http.StatusConflict,
	)

	for _, response := range []*httptest.ResponseRecorder{deletion, change} {
		var conflict httplib.HTTPError

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &conflict))
		require.Equal(t, "resource_in_use", conflict.Kind)
		require.Equal(
			t,
			[]httplib.Dependency{{Type: "alert_rule", ID: rule.ID}},
			conflict.Dependencies,
		)
	}

	f.call(t, http.MethodDelete, path, "", "", http.StatusNoContent)
	f.call(t, http.MethodDelete, path, "", "", http.StatusNotFound)
	f.call(
		t,
		http.MethodDelete,
		recipientPath,
		"",
		recipientETag,
		http.StatusNoContent,
	)

	var actions []string

	err = f.pool.QueryRow(t.Context(), `
		select array_agg(action order by id)
		from audit_events where object_key = $1 and result = 'success'
	`, rule.ID.String()).Scan(&actions)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{"alert_rule.create", "alert_rule.update", "alert_rule.delete"},
		actions,
	)

	var details string

	err = f.pool.QueryRow(t.Context(), `
		select details::text from audit_events where object_key = $1
		  and action = 'alert_rule.update' and result = 'success'
	`, rule.ID.String()).Scan(&details)
	require.NoError(t, err)
	require.Contains(t, details, "Ops failure")
	require.Contains(t, details, "Ops group")
	require.NotContains(t, details, "ops@example.test")
}

func TestPostgresAlertRuleValidationAndMutationRecheck(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	makeRuleAdmin(t, &f)

	recipient, _, _ := alertTestRecipient(t, f)
	smbID := uuid.New()
	_, err := f.pool.Exec(t.Context(), `
		insert into recipients (public_id, name, type) values ($1, 'smb', 'smb')
	`, smbID)
	require.NoError(t, err)

	for _, query := range []string{"enabled=", "enabled=True", "enabled=false&enabled=true", "kind=all", "q=%00"} {
		f.call(
			t,
			http.MethodGet,
			alertRulesPath+"?"+query,
			"",
			"",
			http.StatusBadRequest,
		)
	}

	for _, tc := range []struct {
		path   string
		change func(*alert.RuleInput)
	}{
		{"/recipient", func(in *alert.RuleInput) { in.Recipient = uuid.Nil }},
		{"/recipient", func(in *alert.RuleInput) { in.Recipient = smbID }},
		{"/recipient", func(in *alert.RuleInput) { in.Recipient = uuid.New() }},
		{"/scope/kind", func(in *alert.RuleInput) { in.Scope.Kind = "teams" }},
		{"/scope/ids", func(in *alert.RuleInput) { in.Scope.IDs = []uuid.UUID{uuid.New()} }},
		{"/scope/ids", func(in *alert.RuleInput) { in.Scope = alert.Scope{Kind: "reports"} }},
		{"/scope/ids", func(in *alert.RuleInput) {
			in.Scope = alert.Scope{Kind: "groups", IDs: []uuid.UUID{uuid.New()}}
		}},
		{"/scope/ids", func(in *alert.RuleInput) {
			in.Scope = alert.Scope{Kind: "reports", IDs: []uuid.UUID{recipient, recipient}}
		}},
		{"/events", func(in *alert.RuleInput) { in.Events = nil }},
		{"/events", func(in *alert.RuleInput) { in.Events = []string{"failed", "failed"} }},
		{"/events", func(in *alert.RuleInput) { in.Events = []string{"success"} }},
		{"/cooldown_minutes", func(in *alert.RuleInput) { in.CooldownMinutes = new(int32(1441)) }},
		{"/enabled", func(in *alert.RuleInput) { in.Enabled = nil }},
	} {
		input := alert.RuleInput{
			Name:      "Invalid",
			Enabled:   new(true),
			Scope:     alert.Scope{Kind: "all"},
			Events:    []string{"failed"},
			Recipient: recipient,
		}
		tc.change(&input)

		rejected := f.call(
			t,
			http.MethodPost,
			alertRulesPath,
			alertInputJSON(t, input),
			"",
			http.StatusUnprocessableEntity,
		)
		require.Contains(
			t,
			rejected.Body.String(),
			fmt.Sprintf(`"path":%q`, tc.path),
		)
	}

	report := uuid.New()

	_, err = f.pool.Exec(
		t.Context(),
		"insert into reports (id, name, dsl, everyone_mask) values ($1, 'report', '{}', 5)",
		report,
	)
	require.NoError(t, err)

	input := alert.RuleInput{
		Name:    "Report",
		Enabled: new(true),
		Scope:   alert.Scope{Kind: "reports", IDs: []uuid.UUID{report}},
		Events: []string{
			"partial",
		},
		Recipient:       recipient,
		CooldownMinutes: new(int32(1)),
	}
	body := alertInputJSON(t, input)
	created := f.call(
		t,
		http.MethodPost,
		alertRulesPath,
		body,
		"",
		http.StatusCreated,
	)
	path, etag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)

	_, err = f.pool.Exec(t.Context(), `
		alter table audit_events add constraint test_reject_rule_update
			check (action <> 'alert_rule.update')
	`)
	require.NoError(t, err)

	input.Name = "Audit unavailable"
	f.call(
		t,
		http.MethodPut,
		path,
		alertInputJSON(t, input),
		etag,
		http.StatusInternalServerError,
	)

	unchanged := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.Equal(t, etag, unchanged.Header().Get(httplib.HeaderETag))
	require.JSONEq(t, created.Body.String(), unchanged.Body.String())

	_, err = f.pool.Exec(t.Context(), `
		update accounts set role='editor', permissions = '{}' where id = $1
	`, f.actor.AccountID)
	require.NoError(t, err)

	input.Name = "Stale editor"
	f.call(
		t,
		http.MethodPost,
		alertRulesPath,
		alertInputJSON(t, input),
		"",
		http.StatusForbidden,
	)

	var denied int

	err = f.pool.QueryRow(t.Context(), `
		select count(*) from audit_events where action = 'alert_rule.create' and result = 'denied'
	`).Scan(&denied)
	require.NoError(t, err)
	require.Equal(t, 1, denied)
}

func TestPostgresAlertRuleReadsRecipientTypeUnderLock(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	makeRuleAdmin(t, &f)

	recipient, _, _ := alertTestRecipient(t, f)
	body := alertInputJSON(t, alert.RuleInput{
		Name:      "Concurrent rule",
		Enabled:   new(true),
		Scope:     alert.Scope{Kind: "all"},
		Recipient: recipient,
		Events:    []string{"failed"},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	update, err := f.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = update.Rollback(ctx) }()

	_, err = update.Exec(
		ctx,
		"update recipients set type = 'smb' where public_id = $1",
		recipient,
	)
	require.NoError(t, err)

	done := make(chan *httptest.ResponseRecorder, 1)

	go func() { done <- f.request(ctx, http.MethodPost, alertRulesPath, body, "") }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := f.pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
				and wait_event_type = 'Lock' and query like '-- name: LockRecipient%'
		)`).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, update.Commit(ctx))

	rejected := <-done
	require.Equal(
		t,
		http.StatusUnprocessableEntity,
		rejected.Code,
		rejected.Body.String(),
	)
	require.Contains(t, rejected.Body.String(), `"path":"/recipient"`)
}

func newAlertRulesFixture(t *testing.T) sharedEntityFixture {
	t.Helper()

	f := newSharedEntityFixture(t)
	log := slog.New(slog.DiscardHandler)
	http2.RegisterAlertRuleRoutes(
		common.NewPermRouter(httplib.NewRouterWithMux(f.mux)),
		handlers.NewAlertRulesHandler(
			alert.NewRuleStore(
				f.pool,
				log,
				func(context.Context, uuid.UUID, string, string) (func(*sqlcgen.Queries) error, error) {
					return func(*sqlcgen.Queries) error { return nil }, nil
				},
			),
			4096,
			log,
		),
	)

	return f
}

func alertTestRecipient(
	t *testing.T,
	f sharedEntityFixture,
) (uuid.UUID, string, string) {
	t.Helper()

	response := f.call(
		t,
		http.MethodPost,
		"/recipients",
		`{"name":"inbox","type":"email","email":{"dest":["ops@example.test"],"subject":"Alert"}}`,
		"",
		http.StatusCreated,
	)

	path := response.Header().Get(httplib.Location)
	id, err := uuid.Parse(strings.TrimPrefix(path, "/recipients/"))
	require.NoError(t, err)

	return id, path, response.Header().Get(httplib.HeaderETag)
}

func alertInputJSON(t *testing.T, input alert.RuleInput) string {
	t.Helper()

	data, err := json.Marshal(input)
	require.NoError(t, err)

	return string(data)
}

func TestPostgresAlertRuleHiddenReport(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	recipient, recipientPath, tag := alertTestRecipient(t, f)
	first, second := uuid.New(), uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into reports (id,name,dsl,active,everyone_mask)
 values ($1,'first','{}',true,1),($2,'second','{}',true,2)`,
		first,
		second,
	)
	require.NoError(t, err)

	body := alertInputJSON(t, alert.RuleInput{
		Name:    "Mixed",
		Enabled: new(true),
		Scope: alert.Scope{
			Kind: "reports",
			IDs:  []uuid.UUID{first, second},
		},
		Recipient: recipient,
		Events:    []string{"failed"},
	})
	created := f.call(
		t,
		http.MethodPost,
		alertRulesPath,
		body,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	etag := created.Header().Get(httplib.HeaderETag)

	checkScope := func() {
		t.Helper()

		detail := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

		var rule alert.Rule

		require.NoError(t, json.Unmarshal(detail.Body.Bytes(), &rule))
		require.Equal(t, "reports", rule.Scope.Kind)
		require.ElementsMatch(t, []uuid.UUID{first, second}, rule.Scope.IDs)
	}
	checkScope()

	_, err = f.pool.Exec(t.Context(), `
		with added as (
			insert into access_groups (id, name, name_norm) values ($1, 'Ops', 'ops') returning id
		)
		insert into report_access_groups (report_id, group_id) select $2, id from added
	`, uuid.New(), first)
	require.NoError(t, err)
	checkScope()

	_, err = f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=null where id=$1",
		recipient,
	)
	require.NoError(t, err)

	for _, route := range []string{path, alertRulesPath} {
		response := f.call(
			t,
			http.MethodGet,
			route,
			"",
			"",
			http.StatusOK,
		).Body.String()
		require.Contains(
			t,
			response,
			`"delivery_issue":{"reason":"unavailable"}`,
		)
		require.NotContains(t, response, recipient.String())
	}

	_, err = f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=$2 where id=$1",
		recipient,
		f.actor.AccountID,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set everyone_mask=0 where id=$1",
		second,
	)
	require.NoError(t, err)

	list := f.call(
		t,
		http.MethodGet,
		alertRulesPath+"?limit=1",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"items":[],"total":0}`, list.Body.String())

	hidden := f.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
	require.Empty(t, hidden.Header().Get(httplib.HeaderETag))
	require.NotContains(t, hidden.Body.String(), second.String())
	f.call(t, http.MethodPut, path, body, etag, http.StatusNotFound)
	f.call(t, http.MethodDelete, path, "", "", http.StatusNotFound)

	invalid := f.call(
		t,
		http.MethodPost,
		alertRulesPath,
		body,
		"",
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, invalid.Body.String(), `"path":"/scope/ids"`)
	require.NotContains(t, invalid.Body.String(), second.String())

	blocked := f.call(
		t,
		http.MethodDelete,
		recipientPath,
		"",
		tag,
		http.StatusConflict,
	)
	require.NotContains(
		t,
		blocked.Body.String(),
		strings.TrimPrefix(path, alertRulesPath+"/"),
	)

	_, err = f.pool.Exec(t.Context(), "delete from reports where id=$1", second)
	require.NoError(t, err)
	f.call(t, http.MethodGet, path, "", "", http.StatusNotFound)

	_, err = f.pool.Exec(
		t.Context(),
		"update accounts set role='admin' where id=$1",
		f.actor.AccountID,
	)
	require.NoError(t, err)

	f.actor.Role = auth.RoleAdmin

	detail := f.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.JSONEq(t, created.Body.String(), detail.Body.String())
	f.call(t, http.MethodDelete, path, "", "", http.StatusNoContent)
}

func makeRuleAdmin(t *testing.T, f *sharedEntityFixture) {
	t.Helper()

	_, err := f.pool.Exec(
		t.Context(),
		"update accounts set role='admin' where id=$1",
		f.actor.AccountID,
	)
	require.NoError(t, err)

	f.actor.Role = auth.RoleAdmin
	f.actor.Permissions = auth.EffectivePermissions(auth.RoleAdmin, nil)
}

func TestPostgresDatasetAlertRule(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	recipient, _, _ := alertTestRecipient(t, f)
	id := uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := f.pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into datasets(id,name,description,draft) values ($1,'orders','','{}')",
		id,
	)
	exec("insert into dataset_grants(dataset_id,level) values ($1,'use')", id)

	input := alert.RuleInput{
		Name:      "Orders",
		Enabled:   new(true),
		Recipient: recipient,
		Scope:     alert.Scope{Kind: "datasets", IDs: []uuid.UUID{id}},
		Events: []string{
			"failed",
			"quota",
			"timeout",
			"stale",
			"schema_changed",
			"recovered",
		},
	}
	create := func(status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(
			t,
			http.MethodPost,
			alertRulesPath,
			alertInputJSON(t, input),
			"",
			status,
		)
	}
	create(http.StatusUnprocessableEntity)
	exec("update dataset_grants set level='view' where dataset_id=$1", id)

	created := create(http.StatusCreated)
	used, err := sqlcgen.New(f.pool).
		DatasetInUse(t.Context(), pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)
	require.True(t, used)

	path := created.Header().Get(httplib.Location)
	detail := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

	var got alert.Rule

	require.NoError(t, json.Unmarshal(detail.Body.Bytes(), &got))
	require.Equal(t, input.Scope, got.Scope)
	require.Equal(t, input.Events, got.Events)

	input.Name = "Invalid"
	input.Events = []string{"partial"}

	create(http.StatusUnprocessableEntity)

	input.Scope = alert.Scope{Kind: "all"}
	input.Events = []string{"stale"}

	create(http.StatusUnprocessableEntity)

	// Действующее правило «Все отчёты» не получает события набора.
	admin, all := uuid.New(), uuid.New()
	exec(
		"insert into accounts(id,login,role,source) values ($1,'admin','admin','local')",
		admin,
	)
	exec(
		"insert into alert_rules(id,name,scope_kind,events,recipient_id) select $1,'Reports','all',array['failed'],id from recipients where public_id=$2",
		all,
		recipient,
	)
	exec("update delivery_access set owner_id=$1 where id=$2", admin, all)

	sent := make(chan string, 3)
	p := alert.New(
		f.pool,
		func(_ context.Context, _ models.Recipient, text string) error {
			sent <- text

			return nil
		},
		slog.New(slog.DiscardHandler),
	)
	fire := func(event string) {
		t.Helper()
		require.NoError(t, p.Dataset(t.Context(), id, event))
	}
	expect := func(event string) {
		t.Helper()

		select {
		case msg := <-sent:
			require.Contains(t, msg, id.String())
			require.Contains(t, msg, "Событие: "+event)

		case <-time.After(5 * time.Second):
			t.Fatal("оповещение не доставлено")
		}
	}

	fire("failed")
	expect("failed")
	fire("failed")
	fire("recovered")
	expect("recovered")
	exec("update dataset_grants set level='use' where dataset_id=$1", id)
	f.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		f.call(
			t,
			http.MethodGet,
			alertRulesPath,
			"",
			"",
			http.StatusOK,
		).Body.String(),
	)
	fire("quota")

	var n int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from dataset_alert_state where dataset_id=$1", id).
			Scan(&n),
	)
	require.Equal(t, 1, n)
}

func TestPostgresPanelAlertRule(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	recipient, _, _ := alertTestRecipient(t, f)
	id, cron := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := f.pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into dashboards(id,name,description,draft) values ($1,'sales','','{}')",
		id,
	)
	exec(
		"insert into crons(public_id,name,cron,is_active) values ($1,'daily','0 8 * * *',true)",
		cron,
	)

	panel := &alert.PanelCondition{
		ID:              "sales",
		Column:          "revenue",
		Operator:        "gt",
		Threshold:       new(0.0),
		DurationMinutes: new(int32(5)),
		CronID:          cron,
	}
	input := alert.RuleInput{
		Name: "Revenue", Enabled: new(true), Recipient: recipient,
		Scope:  alert.Scope{Kind: "panel", IDs: []uuid.UUID{id}, Panel: panel},
		Events: []string{"threshold", "no_data", "recovered"},
	}
	create := func(status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(
			t,
			http.MethodPost,
			alertRulesPath,
			alertInputJSON(t, input),
			"",
			status,
		)
	}

	const invalid = http.StatusUnprocessableEntity

	create(invalid)
	exec(
		`insert into dashboard_publications(dashboard_id,version,name,description,definition,dataset_ids,author_id)
	values ($1,1,'sales','','{"panels":[{"id":"sales","source":{"scope":"shared","node":"sales","table":"sales"}},{"id":"note","static":{"kind":"text","content":"Hello"}}]}','{}',$2)`,
		id,
		f.actor.AccountID,
	)
	create(invalid)
	exec(
		"insert into dashboard_grants(dashboard_id,level) values ($1,'view')",
		id,
	)
	create(invalid)
	exec(
		"update delivery_access set owner_id=$1 where id=$2",
		f.actor.AccountID,
		cron,
	)

	panel.ID = "note"

	create(invalid)

	panel.ID = "sales"
	panel.Operator = "eq"

	create(invalid)

	panel.Operator = "gt"
	panel.Threshold = nil

	create(invalid)

	panel.Threshold = new(0.0)
	panel.DurationMinutes = new(int32(-1))

	create(invalid)

	panel.DurationMinutes = new(int32(0))
	input.Events = []string{"failed"}

	create(invalid)

	input.Events = []string{"threshold", "no_data", "recovered"}

	created := create(http.StatusCreated)
	path := created.Header().Get(httplib.Location)
	detail := f.call(t, http.MethodGet, path, "", "", http.StatusOK)

	var got alert.Rule

	require.NoError(t, json.Unmarshal(detail.Body.Bytes(), &got))
	require.Equal(t, input.Scope, got.Scope)
	require.Equal(t, input.Events, got.Events)

	etag := detail.Header().Get(httplib.HeaderETag)
	update := func() {
		t.Helper()

		updated := f.call(
			t,
			http.MethodPut,
			path,
			alertInputJSON(t, input),
			etag,
			http.StatusOK,
		)

		etag = updated.Header().Get(httplib.HeaderETag)
		require.NoError(t, json.Unmarshal(updated.Body.Bytes(), &got))
	}

	const state = `{"Active":true,"Sent":{"threshold":"2026-12-29T10:00:00Z"}}`

	exec(
		"insert into panel_alert_state(rule_id,revision,tick,state) values ($1,$2,now(),$3)",
		got.ID,
		got.Revision,
		state,
	)

	q := sqlcgen.New(f.pool)
	claim := sqlcgen.ClaimPanelAlertParams{
		RuleID:   pgtype.UUID{Bytes: got.ID, Valid: true},
		Revision: got.Revision,
		Tick: pgtype.Timestamptz{
			Time:  time.Now().Add(time.Minute),
			Valid: true,
		},
	}

	input.Name = "Sales total"

	update()

	_, err := q.ClaimPanelAlert(t.Context(), claim)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	claim.Revision = got.Revision

	current, err := q.ClaimPanelAlert(t.Context(), claim)
	require.NoError(t, err)
	require.JSONEq(t, state, string(current))

	panel.Operator = "lt"

	update()

	claim.Revision = got.Revision
	claim.Tick.Time = claim.Tick.Time.Add(time.Minute)
	current, err = q.ClaimPanelAlert(t.Context(), claim)
	require.NoError(t, err)
	require.JSONEq(t, "{}", string(current))

	exec("update crons set is_active=false where public_id=$1", cron)

	input.Enabled = new(false)

	update()
	require.False(t, got.Enabled)
	require.Equal(t, input.Scope, got.Scope)

	used, err := sqlcgen.New(f.pool).
		DashboardDeliveryUses(t.Context(), pgtype.UUID{Bytes: cron, Valid: true})
	require.NoError(t, err)
	require.True(t, used)
	exec("delete from dashboard_grants where dashboard_id=$1", id)
	f.call(t, http.MethodGet, path, "", "", http.StatusNotFound)

	// Архив закрывает данные всем. Администратор может удалить правило и освободить расписание.
	exec("update crons set is_active=true where public_id=$1", cron)
	exec("update dashboards set archived=true where id=$1", id)
	makeRuleAdmin(t, &f)
	f.call(t, http.MethodGet, path, "", "", http.StatusOK)

	input.Name = "Archived"

	create(invalid)
	f.call(t, http.MethodDelete, path, "", "", http.StatusNoContent)

	used, err = sqlcgen.New(f.pool).
		DashboardDeliveryUses(t.Context(), pgtype.UUID{Bytes: cron, Valid: true})
	require.NoError(t, err)
	require.False(t, used)
}
