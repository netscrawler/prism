package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"prism/internal/auth"
	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationCatalog(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/exploration-catalog"

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	owner, _ := fixture.account(t, auth.RoleAdmin)
	_, viewer := fixture.account(t, auth.RoleViewer)
	_, token := fixture.account(t, auth.RoleEditor)
	user := authClient{bearer: token}
	store := connection.NewStore(sqlcgen.New(pool), explorationTestKey(t))

	for name, dsn := range map[string]string{
		"analytics": os.Getenv("PRISM_TEST_DATABASE_URL"),
		"broken":    "host=/no/such/socket password=private_dsn",
	} {
		_, err := store.Insert(
			ctx,
			connection.Postgres,
			name,
			connection.PostgresConfig{DSN: secret.String(dsn)},
			connection.Actor{ID: pg(owner), Login: "owner"},
		)
		require.NoError(t, err)
	}

	_, err := pool.Exec(ctx, `create table "da""ta"(id integer);
 update source_access set everyone_mask=2 where name in ('analytics','broken')`)
	require.NoError(t, err)

	call := newAuthCall(t, pool)
	call(
		authClient{},
		http.MethodGet,
		path+"?connection=analytics",
		"",
		http.StatusUnauthorized,
	)

	get := func(query string, status int) []byte {
		t.Helper()

		got := call(user, http.MethodGet, path+query, "", status)
		validateOpenAPIResponse(t, "GET "+path, got)
		require.NotContains(t, got.Body.String(), "private_dsn")
		require.NotContains(t, got.Body.String(), "/no/such/socket")

		return got.Body.Bytes()
	}
	for _, query := range []string{
		"", "?connection=%20", "?connection=%00", "?connection=%FF",
		"?connection=analytics&connection=analytics",
		"?connection=analytics&q=test",
	} {
		get(query, http.StatusBadRequest)
	}

	get("?connection=@report:private", http.StatusNotFound)
	get("?connection=missing", http.StatusNotFound)
	get("?connection=broken", http.StatusServiceUnavailable)

	const query = "?connection=analytics"

	call(
		authClient{bearer: viewer},
		http.MethodGet,
		path+query,
		"",
		http.StatusNotFound,
	)

	var got postgres.Catalog

	require.NoError(t, json.Unmarshal(get(query, http.StatusOK), &got))
	require.Equal(t, pool.Config().ConnConfig.Database, got.Database)
	require.Contains(
		t,
		got.Objects,
		postgres.CatalogObject{
			Schema:  pool.Config().ConnConfig.RuntimeParams["search_path"],
			Name:    `da"ta`,
			Kind:    "table",
			Columns: []postgres.CatalogColumn{{Name: "id", Type: "integer"}},
		},
	)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=0 where name='analytics'",
	)
	require.NoError(t, err)
	get(query, http.StatusNotFound)
}
