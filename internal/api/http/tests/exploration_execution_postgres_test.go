package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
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
	_, token := fixture.account(t, auth.RoleEditor)
	user := authClient{bearer: token}
	store := connection.NewStore(sqlcgen.New(pool), explorationTestKey(t))
	id, err := store.Insert(
		ctx,
		connection.Postgres,
		"analytics",
		connection.PostgresConfig{
			DSN: secret.String(os.Getenv("PRISM_TEST_DATABASE_URL")),
		},
		connection.Actor{ID: pg(owner), Login: "owner"},
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `create table "da""ta"(n integer, comment text);
        insert into "da""ta" values (1,null),(1,null),(1,null);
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
		Name    string              `json:"name"`
		Columns []map[string]string `json:"columns"`
		Rows    [][]any             `json:"rows"`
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

	denied := call(user, http.MethodPost, url, body, http.StatusNotFound)
	validateOpenAPIResponse(t, operation, denied)

	// Даже ошибка расшифровки не должна выдавать наличие закрытого подключения.
	_, err = pool.Exec(
		ctx,
		"update connections set secrets='broken', revision=revision+1 where id=$1",
		id,
	)
	require.NoError(t, err)
	call(user, http.MethodPost, url, body, http.StatusNotFound)
}
