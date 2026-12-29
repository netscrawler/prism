package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationDependencies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	owner, _ := fixture.account(t, auth.RoleAdmin)
	_, token := fixture.account(t, auth.RoleEditor)
	user := authClient{bearer: token}
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			switch {
			case r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer private-value":
				http.Error(w, "private-value", http.StatusUnauthorized)
			case r.URL.Path == "/api/datasources/proxy/uid/metrics/api/v1/query" && r.URL.Query().Get("query") == "up":
				_, _ = io.WriteString(
					w,
					`{"status":"success","data":{"resultType":"vector","result":[{"metric":{"job":"demo"},"value":[1700000000,"1"]}]}}`,
				)

			case r.URL.Path == "/base/items" && r.URL.Query().Get("group") == "demo" && r.URL.Query().Get("tenant") == "sales":
				_, _ = io.WriteString(w, `[{"job":"demo"}]`)
			default:
				http.Error(w, "private-value", http.StatusBadRequest)
			}
		}),
	)

	defer server.Close()

	q := sqlcgen.New(pool)
	key := explorationTestKey(t)
	store := connection.NewStore(q, key)
	actor := connection.Actor{ID: pg(owner), Login: "owner"}
	_, err := store.Insert(
		ctx,
		connection.Grafana,
		"proxy",
		connection.GrafanaConfig{URL: server.URL, Token: "private-value"},
		actor,
	)
	require.NoError(t, err)

	_, err = store.Insert(
		ctx,
		connection.Prometheus,
		"monitor",
		connection.PrometheusConfig{Grafana: "proxy", DatasourceUID: "metrics"},
		actor,
	)
	require.NoError(t, err)

	_, err = store.Insert(
		ctx,
		connection.HTTP,
		"web",
		connection.HTTPConfig{
			BaseURL: server.URL + "/base?tenant=sales#section",
		},
		actor,
	)
	require.NoError(t, err)

	host := server.Listener.Addr().String()
	value, err := key.Encrypt("linked", host, "private-value")
	require.NoError(t, err)

	_, err = q.InsertSecret(
		ctx,
		sqlcgen.InsertSecretParams{
			ID:             pg(uuid.New()),
			Name:           "linked",
			Host:           host,
			Value:          value,
			UpdatedByID:    actor.ID,
			UpdatedByLogin: actor.Login,
		},
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`update connections set http_secret_name='linked', properties=properties || '{"auth":"bearer"}'::jsonb where name='web';
 update source_access set everyone_mask=2 where name in ('monitor','web')`,
	)
	require.NoError(t, err)

	var call explorationCall = newAuthCall(t, pool)

	validation, check := call.open(t, user)

	for _, invalid := range []string{
		`{"kind":"grafana","connection":"proxy","table":"rules","params":{"limit":"10"}}`,
		`{"kind":"prometheus","connection":"monitor","table":"up","params":{"step":"1"}}`,
		`{"kind":"zabbix","connection":"host","table":"{\"method\":\"host.update\"}"}`,
		`{"kind":"http","connection":"web","table":"../items"}`,
		`{"kind":"http","connection":"web","table":"items","headers":{}}`,
	} {
		check(invalid, 400)
	}

	call(user, http.MethodDelete, validation, "", http.StatusNoContent)

	for dependency, input := range map[string]string{
		"proxy":  `{"kind":"prometheus","connection":"monitor","table":"up"}`,
		"linked": `{"kind":"http","connection":"web","table":"items","params":{"group":"demo"}}`,
	} {
		t.Log(dependency)

		session, execute := call.open(t, user)
		execute(input, 404)

		setAccess := func(mask int) {
			t.Helper()

			_, err := pool.Exec(
				ctx,
				"update source_access set everyone_mask=$1 where name=$2",
				mask,
				dependency,
			)
			require.NoError(t, err)
		}
		setAccess(2)
		require.NotContains(
			t,
			execute(
				strings.Replace(input, `"table":"`, `"table":"bad`, 1),
				503,
			),
			"private-value",
		)
		require.Contains(t, execute(input, 200), "demo")

		_, err := pool.Exec(ctx, "delete from exploration_results")
		require.NoError(t, err)

		var data exploration.Result

		require.NoError(
			t,
			json.Unmarshal([]byte(execute(input, 200)), &data),
		)

		sql := fmt.Sprintf(
			`{"kind":"duckdb","sql":"select * from %s"}`,
			data.Name,
		)
		require.Contains(
			t,
			call(
				user,
				http.MethodPost,
				session+"/sql",
				sql,
				200,
			).Body.String(),
			"demo",
		)

		const history = "/api/v1/exploration-history"

		list := call(user, http.MethodGet, history, "", 200)
		validateOpenAPIResponse(t, "GET "+history, list)
		require.NotContains(t, list.Body.String(), "private-value")

		var entries []exploration.Execution

		require.NoError(t, json.Unmarshal(list.Body.Bytes(), &entries))
		require.GreaterOrEqual(t, len(entries), 2)

		for _, entry := range entries[:2] {
			require.True(t, entry.Available)
		}

		setAccess(0)

		for _, entry := range entries[:2] {
			call(
				user,
				http.MethodGet,
				history+"/"+entry.ID.String()+"/result",
				"",
				404,
			)
		}

		call(user, http.MethodPost, session+"/sql", sql, 404)
		execute(input, 404)
	}
}
