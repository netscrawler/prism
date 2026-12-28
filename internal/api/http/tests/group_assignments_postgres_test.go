package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"prism/internal/alert"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestA03GroupAssignments проверяет, что доступ к правилу снимается без изменения его охвата.
func TestA03GroupAssignments(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	admin := uuid.New()
	ctx := audit.WithActor(t.Context(), audit.Actor{
		ID: admin, Login: "admin", Method: audit.MethodSession,
	})
	_, err := pool.Exec(ctx, `insert into accounts(id,login,role,source)
		values ($1,'admin','admin','local')`, admin)
	require.NoError(t, err)

	token, err := auth.NewSessions(pool).CreateToken(ctx, admin, "test", 1)
	require.NoError(t, err)

	client := authClient{bearer: token.Token}
	group := uuid.New()
	path := "/api/v1/groups/" + group.String()

	_, err = pool.Exec(
		ctx,
		"insert into access_groups(id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into lua_scripts(public_id,name,script) values (md5('script')::uuid,'Normalize','return 1');
		insert into script_access(script_id,owner_id,group_mask) select s.id,a.id,1 from lua_scripts s cross join accounts a;
		insert into connections(id,name,kind,properties,updated_by_login)
			values (md5('db')::uuid,'Warehouse','postgres','{}','admin');
		insert into secrets(id,name,host,value) values (md5('secret')::uuid,'Key','db.test','private-value');
		insert into chats(public_id,chat_id,title,type) values (md5('chat')::uuid,-42,'Team','group');
		insert into recipients(public_id,name,type,chat_id) select md5('recipient')::uuid,'Duty','tg',id from chats;
		insert into crons(public_id,name,cron) values (md5('cron')::uuid,'Daily','0 8 * * *');
		insert into alert_rules(id,name,scope_kind,events,recipient_id)
			select md5('rule')::uuid,'Failure','all',array['failed'],id from recipients;
		update source_access set group_mask=1, owner_id=(select id from accounts);
		update delivery_access set group_mask=1, owner_id=(select id from accounts);
		insert into script_access_groups select script_id,g.id from script_access cross join access_groups g;
		insert into source_access_groups select s.id,g.id from source_access s cross join access_groups g;
		insert into delivery_access_groups select d.id,g.id from delivery_access d cross join access_groups g;
	`)
	require.NoError(t, err)

	rec := call(
		client,
		http.MethodGet,
		path+"/removal-impact",
		"",
		http.StatusOK,
	)

	client.etag = rec.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, client.etag)
	require.NotContains(t, rec.Body.String(), "private-value")

	_, err = pool.Exec(ctx, `
        insert into datasets(id,name,description,draft) values (md5('dataset')::uuid,'Sales','','{}');
        insert into dataset_grants(dataset_id,group_id,level) select md5('dataset')::uuid,id,'view' from access_groups;
    `)
	require.NoError(t, err)
	call(client, http.MethodDelete, path, "", http.StatusConflict)

	rec = call(
		client,
		http.MethodGet,
		path+"/removal-impact",
		"",
		http.StatusOK,
	)
	client.etag = rec.Header().Get(httplib.HeaderETag)

	var impact auth.GroupRemovalImpact

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &impact))
	require.ElementsMatch(t, []auth.GroupAssignment{
		{Kind: "dataset", Name: "Sales"},
		{Kind: "script", Name: "Normalize"},
		{Kind: "connection", Name: "Warehouse"},
		{Kind: "secret", Name: "Key"},
		{Kind: "chat", Name: "Team"},
		{Kind: "recipient", Name: "Duty"},
		{Kind: "cron", Name: "Daily"},
		{Kind: "alert_rule", Name: "Failure"},
	}, impact.Assignments)
	call(client, http.MethodDelete, path, "", http.StatusNoContent)

	var ok bool

	err = pool.QueryRow(ctx, `select
		(select revision=2 from script_access)
		and (select count(*)=2 from source_access where revision=2)
		and (select count(*)=4 from delivery_access where revision=2)
		and (select scope_kind='all' and revision=1 from alert_rules)
		and (select revision=2 from datasets)
        and not exists(select from dataset_grants)
        and not exists(select from script_access_groups)
		and not exists(select from source_access_groups)
		and not exists(select from delivery_access_groups)`).Scan(&ok)
	require.NoError(t, err)
	require.True(t, ok)
}

// TestA03ConcurrentGroupScope проверяет запись правила после ожидания удаления группы.
func TestA03ConcurrentGroupScope(t *testing.T) {
	t.Parallel()

	f := newAlertRulesFixture(t)
	makeRuleAdmin(t, &f)

	recipient, _, _ := alertTestRecipient(t, f)
	group := uuid.New()
	body := alertInputJSON(t, alert.RuleInput{
		Name: "Failure", Enabled: new(true), Recipient: recipient,
		Events: []string{"failed"},
		Scope:  alert.Scope{Kind: "groups", IDs: []uuid.UUID{group}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	_, err := f.pool.Exec(
		ctx,
		"insert into access_groups(id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	require.NoError(t, err)

	deletion, err := f.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = deletion.Rollback(ctx) }()

	_, err = deletion.Exec(ctx, "delete from access_groups where id=$1", group)
	require.NoError(t, err)

	done := make(chan *httptest.ResponseRecorder, 1)

	go func() { done <- f.request(ctx, http.MethodPost, alertRulesPath, body, "") }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := f.pool.QueryRow(ctx, `select exists(
			select from pg_stat_activity where $1=any(pg_blocking_pids(pid))
		)`, deletion.Conn().PgConn().PID()).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, deletion.Commit(ctx))

	rejected := <-done
	require.Equal(
		t,
		http.StatusUnprocessableEntity,
		rejected.Code,
		rejected.Body.String(),
	)
	require.Contains(t, rejected.Body.String(), `"path":"/scope/ids"`)

	var count int

	require.NoError(
		t,
		f.pool.QueryRow(ctx, "select count(*) from alert_rules").Scan(&count),
	)
	require.Zero(t, count)
}
