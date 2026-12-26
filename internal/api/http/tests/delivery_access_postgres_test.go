package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"prism/internal/alert"
	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestG12DeliveryMasks(t *testing.T) {
	f := newSharedEntityFixture(t)
	ctx := t.Context()
	id := uuid.New()
	_, err := f.pool.Exec(
		ctx,
		"insert into crons(public_id,name,cron) values ($1,'g12','0 * * * *')",
		id,
	)
	require.NoError(t, err)

	mask := func(want int) {
		var got int

		require.NoError(
			t,
			f.pool.QueryRow(ctx, "select delivery_permissions($1,$2)", id, f.actor.AccountID).
				Scan(&got),
		)
		require.Equal(t, want, got)
	}
	mask(0)

	_, err = f.pool.Exec(
		ctx,
		"update delivery_access set owner_id=$1 where id=$2",
		f.actor.AccountID,
		id,
	)
	require.NoError(t, err)
	mask(7)

	_, err = f.pool.Exec(
		ctx,
		"update accounts set permissions='{}' where id=$1",
		f.actor.AccountID,
	)
	require.NoError(t, err)
	mask(3)
}

func TestG12DeliveryTransfer(t *testing.T) {
	f := newAlertRulesFixture(t)
	_, path, _ := alertTestRecipient(t, f)
	access := path + "/access"
	other := f

	other.actor.AccountID = uuid.New()
	other.actor.Method = audit.MethodSession

	_, err := f.pool.Exec(
		t.Context(),
		"insert into accounts(id,login,role,source,permissions) values ($1,'other','editor','local',array['manage_delivery'])",
		other.actor.AccountID,
	)
	require.NoError(t, err)

	hidden := other.call(t, "GET", access, "", "", 404)
	require.Empty(t, hidden.Header().Get("ETag"))

	read := f.call(t, "GET", access, "", "", 200)
	tag := read.Header().Get("ETag")

	var input service.ObjectAssignments

	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &input))

	save := func(status int) {
		t.Helper()

		data, marshalErr := json.Marshal(input)
		require.NoError(t, marshalErr)
		f.call(t, "PUT", access, string(data), tag, status)
	}

	group := uuid.New()

	_, err = f.pool.Exec(
		t.Context(),
		"insert into access_groups(id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"insert into account_groups values ($1,$2)",
		other.actor.AccountID,
		group,
	)
	require.NoError(t, err)

	input.Groups.Use = new(true)
	input.GroupIDs = []uuid.UUID{group}

	save(204)
	save(409)
	other.call(t, "GET", path, "", "", 404)

	choices := other.call(t, "GET", "/recipients?purpose=use", "", "", 200)
	require.Contains(t, choices.Body.String(), "inbox")
	require.NotContains(t, choices.Body.String(), "example.test")

	tag = f.call(t, "GET", access, "", "", 200).Header().Get("ETag")
	input.OwnerID = other.actor.AccountID

	save(204)
	f.call(t, "GET", access, "", "", 404)
	other.call(t, "GET", access, "", "", 200)

	var count int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from audit_events where action='recipient.access'").
			Scan(&count),
	)
	require.Equal(t, 2, count)
}

func TestG12AllRulesRequireAdministrator(t *testing.T) {
	f := newAlertRulesFixture(t)
	recipient, _, _ := alertTestRecipient(t, f)
	input := alert.RuleInput{
		Name:      "global",
		Enabled:   new(true),
		Scope:     alert.Scope{Kind: "all"},
		Events:    []string{"failed"},
		Recipient: recipient,
	}
	body := alertInputJSON(t, input)
	f.call(t, "POST", alertRulesPath, body, "", 403)
	makeRuleAdmin(t, &f)

	response := f.call(t, "POST", alertRulesPath, body, "", 201)
	access := response.Header().Get("Location") + "/access"
	other := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		"insert into accounts(id,login,role,source,permissions) values ($1,'other','editor','local',array['manage_delivery'])",
		other,
	)
	require.NoError(t, err)

	read := f.call(t, "GET", access, "", "", 200)
	require.NotContains(t, read.Body.String(), other.String())

	var assignments service.ObjectAssignments

	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &assignments))

	assignments.OwnerID = other

	data, err := json.Marshal(assignments)
	require.NoError(t, err)
	f.call(t, "PUT", access, string(data), read.Header().Get("ETag"), 422)
}

func TestG12AlertHiddenDependencies(t *testing.T) {
	f := newAlertRulesFixture(t)
	recipient, _, _ := alertTestRecipient(t, f)
	group, report := uuid.New(), uuid.New()
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := f.pool.Exec(t.Context(), query, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into access_groups(id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	exec("insert into reports(id,name,dsl) values ($1,'private','{}')", report)

	body := alertInputJSON(
		t,
		alert.RuleInput{
			Name:      "Ops",
			Enabled:   new(true),
			Scope:     alert.Scope{Kind: "groups", IDs: []uuid.UUID{group}},
			Events:    []string{"failed"},
			Recipient: recipient,
		},
	)
	path := f.call(t, "POST", alertRulesPath, body, "", 201).
		Header().
		Get("Location")
	other := uuid.New()
	exec(
		"insert into access_groups(id,name,name_norm) values ($1,'Other','other')",
		other,
	)
	exec("insert into report_alert_groups values ($1,$2)", report, other)

	replacement := strings.Replace(body, group.String(), other.String(), 1)
	etag := f.call(t, "GET", path, "", "", 200).Header().Get("ETag")
	f.call(t, "PUT", path, replacement, etag, 422)
	exec("update delivery_access set owner_id=null where id=$1", recipient)

	for _, url := range []string{path, alertRulesPath} {
		require.NotContains(
			t,
			f.call(t, "GET", url, "", "", 200).Body.String(),
			recipient.String(),
		)
	}

	exec("insert into report_alert_groups values ($1,$2)", report, group)

	for _, url := range []string{path, path + "/access"} {
		f.call(t, "PUT", url, "", "", 404)
		f.call(t, "GET", url, "", "", 404)
	}

	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		f.call(t, "GET", alertRulesPath, "", "", 200).Body.String(),
	)
	f.call(t, "POST", alertRulesPath, body, "", 422)
}

func TestG12DeliveryReferences(t *testing.T) {
	f := newSharedEntityFixture(t)
	ctx := t.Context()

	_, _, _ = alertTestRecipient(t, f)
	f.call(
		t,
		"POST",
		"/crons",
		`{"name":"daily","cron":"0 9 * * *","enabled":true,"event_type":0}`,
		"",
		201,
	)

	actor := uuid.New()
	_, err := f.pool.Exec(
		ctx,
		"insert into accounts(id,login,role,source) values ($1,'other','editor','local')",
		actor,
	)
	require.NoError(t, err)

	q := sqlcgen.New(f.pool)
	report := dsl.Report{
		Recipients: []string{"inbox"},
		Crons:      []string{"daily"},
	}
	check := func(allowed bool) {
		t.Helper()

		fields, readErr := q.GetEditorDictionaryNames(
			ctx,
			pgtype.UUID{Bytes: actor, Valid: true},
		)
		require.NoError(t, readErr)

		_, validation, validateErr := store.ValidateReportReferences(
			ctx,
			q,
			report,
			actor,
		)
		require.NoError(t, validateErr)

		if allowed {
			require.Equal(t, report.Recipients, fields.Recipients)
			require.Equal(t, report.Crons, fields.Crons)
			require.Empty(t, validation.Fields)
		} else {
			require.Empty(t, fields.Recipients)
			require.Empty(t, fields.Crons)
			require.Len(t, validation.Fields, 2)
			require.Equal(t, "recipient_not_found", validation.Fields[1].Code)
			require.Equal(t, "cron_not_found", validation.Fields[0].Code)
		}
	}
	check(false)

	_, err = f.pool.Exec(ctx, "update delivery_access set everyone_mask=2")
	require.NoError(t, err)
	check(true)

	_, err = f.pool.Exec(ctx, "update delivery_access set everyone_mask=1")
	require.NoError(t, err)
	check(false)
}
