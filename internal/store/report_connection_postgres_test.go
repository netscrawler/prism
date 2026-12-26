package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/dsl"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func postgresReportPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	return testpostgres.NewPool(t, "../../migrations/init.sql")
}

func connectionAdmin(t *testing.T, pool *pgxpool.Pool) audit.Actor {
	t.Helper()

	actor := audit.Actor{
		ID:     uuid.New(),
		Login:  "integration-test",
		Method: audit.MethodSession,
	}
	_, err := pool.Exec(
		t.Context(),
		`insert into accounts(id,login,display_name,source,role,password_hash)
        values($1,$2,'test','local','admin','unused')`,
		actor.ID,
		actor.Login,
	)
	require.NoError(t, err)

	return actor
}

func TestPostgresConnectionDeleteWaitsForArchivedReference(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	admin := connectionAdmin(t, pool)

	ctx = audit.WithActor(ctx, admin)
	ctx = auth.WithPrincipal(
		ctx,
		auth.Principal{
			AccountID: admin.ID,
			Login:     admin.Login,
			Role:      auth.RoleAdmin,
		},
	)

	q := sqlcgen.New(pool)
	id, err := connection.NewStore(q, nil).Insert(
		ctx, connection.HTTP, "billing",
		connection.HTTPConfig{BaseURL: "https://example.test/data"},
		connection.Actor{Login: "integration-test"},
	)
	require.NoError(t, err)

	source, err := connection.NewProvider(ctx, q, nil)
	require.NoError(t, err)

	write, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = write.Rollback(ctx) }()

	reportQueries := q.WithTx(write)
	require.NoError(t, lockNodeConnection(ctx, reportQueries, dsl.Node{
		Component: "src.http", Connection: "billing",
	}, admin.ID))

	raw := strings.Replace(testReportDSL, `"component": "src.http"`,
		`"component": "src.http", "connection": "billing"`, 1)

	raw = strings.Replace(raw, `{"card_uuid": "https://example.test/data"}`,
		`{}`, 1)

	reportID, err := reportQueries.CreateReportDSL(ctx,
		sqlcgen.CreateReportDSLParams{
			ID:   pgtype.UUID{Bytes: uuid.New(), Valid: true},
			Name: "orders",
			Dsl:  []byte(raw),
		})
	require.NoError(t, err)

	_, err = write.Exec(
		ctx, "update reports set archived = true where id = $1", reportID,
	)
	require.NoError(t, err)

	service := connection.NewService(
		source,
		pool,
		deps.NewConnectionUsageFinder,
	)
	done := make(chan error, 1)

	go func() { done <- service.Delete(ctx, uuid.UUID(id.Bytes), 1) }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
				and wait_event_type = 'Lock'
				and query like '%from connections%for update%'
		)`).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, write.Commit(ctx))

	var inUse *connection.InUseError

	require.ErrorAs(t, <-done, &inUse)
	require.Equal(t, []connection.Usage{{
		ReportID:   uuid.UUID(reportID.Bytes),
		ReportName: "orders",
		Archived:   true,
		NodeIDs:    []string{"orders"},
	}}, inUse.Usage)
}

func TestPostgresConnectionCRUDPreservesSecretAndRecordsAudit(
	t *testing.T,
) {
	t.Parallel()

	const dsn = "postgres://reader:fixture-password@example.test/report"

	pool := postgresReportPool(t)
	ctx := audit.WithActor(t.Context(), connectionAdmin(t, pool))
	q := sqlcgen.New(pool)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cipher, err := secret.NewCipher(key)
	require.NoError(t, err)

	connections := connection.NewStore(q, cipher)
	actor := connection.Actor{Login: "integration-test"}

	_, err = connections.Insert(ctx, connection.Grafana, "seed",
		connection.GrafanaConfig{URL: "https://example.test"}, actor)
	require.NoError(t, err)

	source, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	service := connection.NewService(
		source,
		pool,
		deps.NewConnectionUsageFinder,
	)
	created, err := service.Create(ctx, connection.WriteInput{
		Name: "orders",
		Kind: connection.Postgres,
		Secrets: map[string]json.RawMessage{
			"dsn": json.RawMessage(`"` + dsn + `"`),
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), created.Revision)
	require.True(t, created.Secrets["dsn"])

	updated, err := service.Update(ctx, created.ID, created.Revision,
		connection.WriteInput{
			Name: created.Name,
			Kind: created.Kind,
			Properties: map[string]json.RawMessage{
				"read_only": json.RawMessage("false"),
			},
		})
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.Revision)

	current, err := connection.GetConfig[connection.PostgresConfig](
		ctx, source, connection.Postgres, created.Name,
	)
	require.NoError(t, err)
	require.Equal(t, dsn, current.DSN.Value())
	require.NotNil(t, current.ReadOnly)
	require.False(t, *current.ReadOnly)

	require.NoError(t, service.Delete(ctx, updated.ID, updated.Revision))

	_, err = service.Get(ctx, updated.ID)
	require.ErrorIs(t, err, connection.ErrNotFound)

	var events string

	err = pool.QueryRow(ctx, `select string_agg(action || ' ' || details::text, ' ' order by id)
		from audit_events where object_key = $1`, created.ID.String()).
		Scan(&events)
	require.NoError(t, err)
	require.Contains(t, events, "connection.create")
	require.Contains(t, events, "connection.update")
	require.Contains(t, events, "connection.delete")
	require.Contains(t, events, `"dsn": true`)
	require.NotContains(t, events, "fixture-password")
}
