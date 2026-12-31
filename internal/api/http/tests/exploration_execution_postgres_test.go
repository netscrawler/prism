package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func explorationTestKey(t *testing.T) *secret.Cipher {
	t.Helper()

	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	return key
}

func TestPostgresExplorationExecution(t *testing.T) {
	t.Parallel()

	const (
		path      = "/api/v1/exploration-sessions"
		operation = "POST " + path + "/{session_id}/execute"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	owner, adminToken := fixture.account(t, auth.RoleAdmin)
	userID, token := fixture.account(t, auth.RoleEditor)
	user := authClient{bearer: token}
	store := connection.NewStore(sqlcgen.New(pool), explorationTestKey(t))
	id, err := store.Insert(
		ctx,
		connection.Postgres,
		"analytics",
		connection.PostgresConfig{
			StatementTimeout: 250 * time.Millisecond,
			DSN: secret.String(
				os.Getenv("PRISM_TEST_DATABASE_URL"),
			),
		},
		connection.Actor{ID: pg(owner), Login: "owner"},
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `create table "da""ta"(n integer, comment text);
        insert into "da""ta" values (1,null),(1,null),(1,null);
        create view slow_read as select 1 as n from pg_sleep(5);
        create view far_future as select date '10000-01-01' as day;
        update exploration_limits set limits=limits || '{"rows":2}';
        update source_access set everyone_mask=2 where name='analytics'`)
	require.NoError(t, err)

	call := newAuthCall(t, pool)
	created := call(user, http.MethodPost, path, "", http.StatusCreated)

	var session struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &session))

	url := path + "/" + session.ID.String() + "/execute"
	body := fmt.Sprintf(
		`{"kind":"postgres","connection":"analytics","schema":%q,"table":"da\"ta"}`,
		pool.Config().ConnConfig.RuntimeParams["search_path"],
	)
	call(authClient{}, http.MethodPost, url, body, http.StatusUnauthorized)
	call(
		authClient{bearer: adminToken},
		http.MethodPost,
		url,
		body,
		http.StatusNotFound,
	)
	call(
		user,
		http.MethodPost,
		url,
		strings.Replace(body, "analytics", "@report:private", 1),
		http.StatusNotFound,
	)
	call(
		user,
		http.MethodPost,
		url,
		strings.Replace(body, "postgres", "http", 1),
		http.StatusBadRequest,
	)
	call(
		user,
		http.MethodPost,
		url,
		strings.Replace(body, "{", `{"sql":"DELETE FROM data",`, 1),
		http.StatusBadRequest,
	)

	success := call(user, http.MethodPost, url, body, http.StatusOK)
	validateOpenAPIResponse(t, operation, success)

	var result struct {
		Name         string              `json:"name"`
		Completeness string              `json:"completeness"`
		Columns      []map[string]string `json:"columns"`
		Rows         [][]any             `json:"rows"`
	}

	require.NoError(t, json.Unmarshal(success.Body.Bytes(), &result))
	require.NotEmpty(t, result.Name)
	require.Equal(
		t,
		[]map[string]string{
			{"name": "n", "type": "integer"},
			{"name": "comment", "type": "string"},
		},
		result.Columns,
	)
	require.Equal(t, [][]any{{float64(1), nil}, {float64(1), nil}}, result.Rows)

	future := strings.Replace(body, `da\"ta`, "far_future", 1)
	call(user, http.MethodPost, url, future, http.StatusServiceUnavailable)

	bad := call(
		user,
		http.MethodPost,
		url,
		strings.Replace(
			body,
			`da\"ta`,
			`da\"ta\"; DROP TABLE \"da\"\"ta\"; --`,
			1,
		),
		http.StatusServiceUnavailable,
	)
	validateOpenAPIResponse(t, operation, bad)
	require.NotContains(t, bad.Body.String(), "DROP TABLE")
	require.NotContains(
		t,
		bad.Body.String(),
		os.Getenv("PRISM_TEST_DATABASE_URL"),
	)

	const (
		history  = "/api/v1/exploration-history"
		snapshot = "GET " + history + "/{execution_id}/result"
	)

	admin := authClient{bearer: adminToken}

	call(authClient{}, http.MethodGet, history, "", http.StatusUnauthorized)

	foreign := call(admin, http.MethodGet, history, "", http.StatusOK)
	require.JSONEq(t, "[]", foreign.Body.String())

	for _, query := range []string{"?owner=x", "?q=a&q=b", "?q=%00", "?q=%ff", "?q=" + strings.Repeat("x", 201)} {
		call(user, http.MethodGet, history+query, "", http.StatusBadRequest)
	}

	list := func(q string) []exploration.Execution {
		t.Helper()

		response := call(user, http.MethodGet, history+q, "", http.StatusOK)
		validateOpenAPIResponse(t, "GET "+history, response)
		require.NotContains(
			t,
			response.Body.String(),
			os.Getenv("PRISM_TEST_DATABASE_URL"),
		)

		var entries []exploration.Execution

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &entries))

		return entries
	}

	failed := list("?q=FAR_future")
	require.Len(t, failed, 1)
	require.Equal(t, "failed", failed[0].Status)
	require.Equal(t, "execution_failed", failed[0].ErrorCode)
	require.False(t, failed[0].Available)

	entries := list("?q=ALYT")
	require.Len(t, entries, 3)

	entry := entries[2]
	require.Equal(t, "success", entry.Status)
	require.Empty(t, entry.ErrorCode)
	require.True(t, entry.Available)
	require.Equal(t, "analytics", entry.Connection)
	require.Equal(
		t,
		pool.Config().ConnConfig.RuntimeParams["search_path"],
		entry.Schema,
	)
	require.Equal(t, `da"ta`, entry.Table)
	require.Equal(t, int64(2), entry.Rows)
	require.Equal(t, int64(2), entry.RowLimit)
	require.NotZero(t, entry.StartedAt)

	item := history + "/" + entry.ID.String() + "/result"
	call(admin, http.MethodGet, item, "", http.StatusNotFound)
	call(user, http.MethodGet, item+"?q=x", "", http.StatusBadRequest)

	got := call(user, http.MethodGet, item, "", http.StatusOK)
	validateOpenAPIResponse(t, snapshot, got)
	require.Equal(
		t,
		int64(len(strings.TrimSpace(got.Body.String()))),
		entry.Bytes,
	)
	require.JSONEq(
		t,
		`{"columns":[{"name":"n","type":"integer"},{"name":"comment","type":"string"}],"rows":[[1,null],[1,null]],"row_limit":2,"completeness":"unknown"}`,
		got.Body.String(),
	)

	_, err = pool.Exec(
		ctx,
		"update exploration_results set expires_at=now() where execution_id=$1",
		entry.ID,
	)
	require.NoError(t, err)

	expired := call(user, http.MethodGet, item, "", http.StatusNotFound)
	validateOpenAPIResponse(t, snapshot, expired)
	require.False(t, list("?q=ALYT")[2].Available)

	// Именованное исследование требует и права запуска, и личного доступа к источнику.
	saved := call(
		admin,
		http.MethodPost,
		explorationsURL,
		namedWorkspace,
		http.StatusCreated,
	)

	var named struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &named))

	namedURL := explorationsURL + "/" + named.ID.String()

	admin.etag = saved.Header().Get(httplib.HeaderETag)

	grant := func(level string) {
		t.Helper()

		grants := fmt.Sprintf(
			`{"users":[{"id":%q,"level":%q}],"groups":[]}`,
			userID,
			level,
		)
		response := call(
			admin,
			http.MethodPut,
			namedURL+"/access",
			grants,
			http.StatusOK,
		)

		admin.etag = response.Header().Get(httplib.HeaderETag)
	}
	namedBody := fmt.Sprintf(`{"exploration_id":%q,%s`, named.ID, body[1:])

	sqlURL := path + "/" + session.ID.String() + "/sql"
	exportURL := path + "/" + session.ID.String() + "/resume?export=true&exploration_id=" + named.ID.String()

	const sqlBody = `{"kind":"postgres","connection":"analytics","sql":"select @x::text as msg, generate_series(1,5) as n","params":{"x":"ok","accessToken":"private"}}`

	namedSQL := fmt.Sprintf(`{"exploration_id":%q,%s`, named.ID, sqlBody[1:])

	grant("view")
	call(
		user,
		http.MethodPost,
		sqlURL,
		namedSQL,
		http.StatusNotFound,
	)
	call(user, http.MethodPost, url, namedBody, http.StatusNotFound)
	grant("execute")
	call(user, http.MethodPost, url, namedBody, http.StatusOK)
	require.Equal(t, &named.ID, list("")[0].ExplorationID)
	call(user, http.MethodPost, sqlURL, namedSQL, http.StatusOK)

	matches := list("?q=GENERATE_series")
	require.Len(t, matches, 1)
	require.Equal(t, &named.ID, matches[0].ExplorationID)
	call(user, http.MethodPost, exportURL, "", http.StatusOK)
	grant("view")
	call(user, http.MethodPost, exportURL, "", http.StatusNotFound)
	call(user, http.MethodPost, sqlURL, namedSQL, http.StatusNotFound)
	call(user, http.MethodPost, url, namedBody, http.StatusNotFound)
	grant("execute")

	draft := call(user, http.MethodGet, draftURL, "", http.StatusOK)

	user.etag = draft.Header().Get(httplib.HeaderETag)
	call(user, http.MethodPut, draftURL, workspace, http.StatusOK)

	item = history + "/" + list("")[0].ID.String() + "/result"
	call(user, http.MethodGet, item, "", http.StatusOK)

	slow := strings.Replace(body, `da\"ta`, "slow_read", 1)
	call(user, http.MethodPost, url, slow, http.StatusServiceUnavailable)

	timedOut := list("?q=slow_read")
	require.Len(t, timedOut, 1)
	require.Equal(t, "timeout", timedOut[0].Status)
	require.Equal(t, "timeout", timedOut[0].ErrorCode)
	require.False(t, timedOut[0].Available)

	call(admin, http.MethodPost, sqlURL, sqlBody, http.StatusNotFound)

	for _, badSQL := range []string{
		`{"kind":"duckdb","sql":"set threads=2"}`,
		`{"kind":"postgres","sql":"select 1"}`,
		`{"kind":"duckdb","sql":"select 1","params":{"bad key":"x"}}`,
		`{"kind":"duckdb","sql":"select $x","params":{"x":null}}`,
		`{"kind":"duckdb","sql":"select 1","params":null}`,
		`{"kind":"postgres","connection":"analytics","sql":"EXPLAIN ANALYZE DELETE FROM t"}`,
	} {
		call(user, http.MethodPost, sqlURL, badSQL, http.StatusBadRequest)
	}

	response := call(user, http.MethodPost, sqlURL, sqlBody, http.StatusOK)
	validateOpenAPIResponse(t, "POST "+path+"/{session_id}/sql", response)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Rows, 2)
	require.Equal(t, "truncated", result.Completeness)

	local := fmt.Sprintf(
		`{"kind":"duckdb","sql":"select msg, n + 1 as n from %s order by n"}`,
		result.Name,
	)

	response = call(user, http.MethodPost, sqlURL, local, http.StatusOK)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(
		t,
		[][]any{{"ok", float64(2)}, {"ok", float64(3)}},
		result.Rows,
	)

	latest := list("")
	require.JSONEq(t, `{"x":"ok"}`, string(latest[1].Params))
	require.Equal(t, connection.Kind("duckdb"), latest[0].Kind)

	derived := history + "/" + latest[0].ID.String() + "/result"
	call(user, http.MethodGet, derived, "", http.StatusOK)

	fail := call(
		user,
		http.MethodPost,
		sqlURL,
		`{"kind":"postgres","connection":"analytics","sql":"select secret_column from private_table","params":{"password":"sensitive"}}`,
		http.StatusServiceUnavailable,
	)
	require.NotContains(t, fail.Body.String(), "private_table")
	require.JSONEq(t, "{}", string(list("")[0].Params))
	require.NotContains(
		t,
		fail.Body.String(),
		os.Getenv("PRISM_TEST_DATABASE_URL"),
	)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, `select count(*) from "da""ta"`).Scan(&count),
	)
	require.Equal(t, 3, count)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=0 where id=$1",
		id,
	)
	require.NoError(t, err)

	call(user, http.MethodGet, item, "", http.StatusNotFound)

	call(user, http.MethodPost, exportURL, "", http.StatusNotFound)
	call(user, http.MethodPost, sqlURL, local, http.StatusNotFound)
	call(user, http.MethodPost, sqlURL, sqlBody, http.StatusNotFound)
	call(user, http.MethodGet, derived, "", http.StatusNotFound)

	call(user, http.MethodPost, sqlURL, namedSQL, http.StatusNotFound)

	denied := call(user, http.MethodPost, url, namedBody, http.StatusNotFound)
	validateOpenAPIResponse(t, operation, denied)

	// Даже ошибка расшифровки не должна выдавать наличие закрытого подключения.
	_, err = pool.Exec(
		ctx,
		"update connections set secrets='broken', revision=revision+1 where id=$1",
		id,
	)
	require.NoError(t, err)
	call(user, http.MethodPost, url, body, http.StatusNotFound)

	call(
		user,
		http.MethodDelete,
		path+"/"+session.ID.String(),
		"",
		http.StatusNoContent,
	)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=2 where id=$1",
		id,
	)
	require.NoError(t, err)
	call(user, http.MethodGet, item, "", http.StatusOK)

	// При замене освободим зарезервированное имя, чтобы проверить привязку к UUID.
	_, err = pool.Exec(ctx, `delete from connections where name='analytics';
		update source_access set name='retired' where name='analytics';
		insert into connections(id,name,kind,properties,updated_by_id,updated_by_login,revision)
		select '00000000-0000-4000-8000-000000000065','analytics','postgres','{}',id,'owner',1 from accounts where role='admin' limit 1;
		update source_access set everyone_mask=2 where name='analytics'`)
	require.NoError(t, err)
	call(user, http.MethodGet, item, "", http.StatusNotFound)

	_, err = pool.Exec(ctx, "delete from exploration_results")
	require.NoError(t, err)
	require.JSONEq(
		t,
		workspace,
		call(user, http.MethodGet, draftURL, "", http.StatusOK).Body.String(),
	)

	restored := call(user, http.MethodGet, namedURL, "", http.StatusOK)

	var snapshotDoc struct {
		Document json.RawMessage `json:"document"`
	}

	require.NoError(t, json.Unmarshal(restored.Body.Bytes(), &snapshotDoc))
	require.JSONEq(t, namedWorkspace, string(snapshotDoc.Document))
}

func TestPostgresExplorationSQLLibrary(t *testing.T) {
	t.Parallel()

	const (
		library = "/api/v1/exploration-sql-library"
		query   = `{"type":"query","name":"Заказы","kind":"postgres","connection":"sales","sql":"select @x, @token","params":{"x":"ok"}}`
		duck    = `{"type":"query","name":"Итог","kind":"duckdb","sql":"select 1"}`
		snippet = `{"type":"snippet","name":"Фильтр","sql":" where x = "}`
	)

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleViewer)
	_, other := fixture.account(t, auth.RoleAdmin)
	user := authClient{bearer: token}
	call := newAuthCall(t, pool)
	call(authClient{}, http.MethodGet, library, "", http.StatusUnauthorized)
	call(user, http.MethodGet, library+"?owner=id", "", http.StatusBadRequest)

	for _, invalid := range []string{
		`{}`,
		strings.Replace(snippet, "Фильтр", " ", 1),
		strings.Replace(snippet, " where x = ", "", 1),
		strings.Replace(snippet, "snippet", "other", 1),
		strings.Replace(snippet, "{", `{"params":{},`, 1),
		strings.Replace(duck, "{", `{"owner":"x",`, 1),
		strings.Replace(duck, "{", `{"connection":"sales",`, 1),
		strings.Replace(duck, "duckdb", "postgres", 1),
		strings.Replace(query, `"ok"`, "null", 1),
		strings.Replace(query, `"x":"ok"`, `"bad key":"ok"`, 1),
	} {
		call(user, http.MethodPost, library, invalid, http.StatusBadRequest)
	}

	for _, entry := range []string{query, duck, snippet} {
		body := strings.Replace(
			entry,
			`"x":"ok"`,
			`"x":"ok","token":"private"`,
			1,
		)
		response := call(
			user,
			http.MethodPost,
			library,
			body,
			http.StatusCreated,
		)
		validateOpenAPIResponse(t, "POST "+library, response)
		require.JSONEq(t, entry, response.Body.String())
	}

	list := call(user, http.MethodGet, library, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+library, list)
	require.JSONEq(t, "["+snippet+","+duck+","+query+"]", list.Body.String())

	foreign := call(
		authClient{bearer: other},
		http.MethodGet,
		library,
		"",
		http.StatusOK,
	)
	require.JSONEq(t, "[]", foreign.Body.String())
}

func TestPostgresExplorationSQLResult(t *testing.T) {
	t.Parallel()

	const sessions = "/api/v1/exploration-sessions"

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleViewer)
	user := authClient{bearer: token}
	call := newAuthCall(t, pool)

	var session struct {
		ID string `json:"id"`
	}

	created := call(user, http.MethodPost, sessions, "", http.StatusCreated)
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &session))

	query := func(sql string) exploration.Result {
		t.Helper()

		body := fmt.Sprintf(`{"kind":"duckdb","sql":%q}`, sql)
		response := call(
			user,
			http.MethodPost,
			sessions+"/"+session.ID+"/sql",
			body,
			http.StatusOK,
		)

		var result exploration.Result

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))

		return result
	}

	const history = "/api/v1/exploration-history"

	result := query(
		"select amount, amount::varchar as original, typeof(amount) as dtype " +
			"from (values (123456789012345.67),(123456789012345.68),(123456789012345.69),(0.00),(null)) t(amount) " +
			"order by amount nulls last",
	)
	require.Equal(t, "number", string(result.Columns[0].Type))

	const dtype = "DECIMAL(17,2)"

	require.Equal(t, [][]any{
		{"0.00", "0.00", dtype},
		{"123456789012345.67", "123456789012345.67", dtype},
		{"123456789012345.68", "123456789012345.68", dtype},
		{"123456789012345.69", "123456789012345.69", dtype},
		{nil, nil, dtype},
	}, result.Rows)

	var entries []exploration.Execution

	list := call(user, http.MethodGet, history, "", http.StatusOK)
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &entries))
	require.Len(t, entries, 1)

	item := history + "/" + entries[0].ID.String() + "/result"
	_, other := fixture.account(t, auth.RoleAdmin)
	call(
		authClient{bearer: other},
		http.MethodGet,
		item,
		"",
		http.StatusNotFound,
	)

	snapshot := call(user, http.MethodGet, item, "", http.StatusOK)

	var saved exploration.Snapshot

	require.NoError(t, json.Unmarshal(snapshot.Body.Bytes(), &saved))
	require.Equal(t, result.Snapshot, saved)

	again := query(
		"select amount, original, typeof(amount) as dtype from " + result.Name + " order by amount nulls last",
	)
	require.Equal(t, result.Rows, again.Rows)

	const sql = "select case when i=100001 then 900001 else 1 end as amount " +
		"from range(1,100002) as src(i) order by i"

	require.Equal(
		t,
		[][]any{{float64(1000001)}},
		query("select sum(amount) from ("+sql+") as t").Rows,
	)

	large := query(sql)
	require.Len(t, large.Rows, 100000)
	require.Equal(t, "truncated", large.Completeness)
	require.Equal(
		t,
		[][]any{{float64(100000)}},
		query("select sum(amount) from "+large.Name).Rows,
	)
}
