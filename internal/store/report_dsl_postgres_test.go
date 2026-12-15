package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func postgresReportPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	return testpostgres.NewPool(t, "../../migrations/init.sql")
}

func TestPostgresReportCronValidatesOnlyNewExpressions(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	q := sqlcgen.New(pool)

	cron := models.Cron{Name: "daily", Cron: "@daily"}
	_, err := reports.getOrCreateCron(t.Context(), q, cron)
	require.ErrorIs(t, err, models.ErrInvalidCron)

	cron.Cron = "0 9 * * *"

	id, err := reports.getOrCreateCron(t.Context(), q, cron)
	require.NoError(t, err)

	cron.Cron = "@daily"

	reused, err := reports.getOrCreateCron(t.Context(), q, cron)
	require.NoError(t, err)
	require.Equal(t, id, reused)
}

func TestPostgresReportDSLSeparatesNodesAndPreservesJSON(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	other := strings.Replace(
		testReportDSL,
		`"name": "orders"`,
		`"name": "other"`,
		1,
	)
	require.NoError(
		t,
		reports.CreateDSL(t.Context(), []byte(testReportDSL), nil, nil, nil),
	)
	require.NoError(
		t,
		reports.CreateDSL(t.Context(), []byte(other), nil, nil, nil),
	)

	changed := strings.Replace(
		testReportDSL,
		"example.test/data",
		"example.test/new",
		1,
	)
	_, err := pool.Exec(
		t.Context(),
		"update reports set dsl = $2::json where name = $1",
		"orders",
		[]byte(changed),
	)
	require.NoError(t, err)

	report, err := reports.GetByName(t.Context(), "other")
	require.NoError(t, err)
	require.Equal(t, other, string(report.DSL))

	report, err = reports.GetByName(t.Context(), "orders")
	require.NoError(t, err)
	require.Equal(t, changed, string(report.DSL))
}

func TestPostgresReportDSLUpdatesSchedulerRevisionWhenLinkingCrons(
	t *testing.T,
) {
	t.Parallel()

	pool := postgresReportPool(t)
	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	q := sqlcgen.New(pool)
	before, err := q.GetSchedulerState(t.Context())
	require.NoError(t, err)

	raw := []byte(
		strings.Replace(
			testReportDSL,
			`"nodes":`,
			`"crons":["daily","weekly"],"nodes":`,
			1,
		),
	)
	crons := []models.Cron{
		{Name: "daily", Cron: "0 9 * * *"},
		{Name: "weekly", Cron: "@weekly"},
	}

	err = reports.CreateDSL(t.Context(), raw, nil, crons, nil)
	require.ErrorIs(t, err, models.ErrInvalidCron)

	failed, err := q.GetSchedulerState(t.Context())
	require.NoError(t, err)
	require.Equal(t, before.DesiredRevision, failed.DesiredRevision)

	crons[1].Cron = "0 9 * * 1"
	require.NoError(t, reports.CreateDSL(t.Context(), raw, nil, crons, nil))

	saved, err := q.GetSchedulerState(t.Context())
	require.NoError(t, err)
	require.Equal(t, before.DesiredRevision+1, saved.DesiredRevision)
}

func TestPostgresSecretDeleteWaitsForArchivedReportReference(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	_, err := pool.Exec(
		ctx,
		"insert into secrets(id, name, value, host) values ($1, 'billing', '', 'example.test')",
		uuid.New(),
	)
	require.NoError(t, err)

	write, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = write.Rollback(ctx) }()

	q := sqlcgen.New(write)

	_, err = q.LockSecretReference(ctx, "billing")
	require.NoError(t, err)

	raw := strings.Replace(
		testReportDSL,
		`"card_uuid":`,
		`"secret": "billing", "card_uuid":`,
		1,
	)
	id, err := q.CreateReportDSL(ctx, sqlcgen.CreateReportDSLParams{
		ID: pgtype.UUID{
			Bytes: uuid.New(),
			Valid: true,
		},
		Name: "orders",
		Dsl:  []byte(raw),
	})
	require.NoError(t, err)

	_, err = write.Exec(
		ctx,
		"update reports set archived = true where id = $1",
		id,
	)
	require.NoError(t, err)

	secrets := NewSecretStore(pool, nil)
	done := make(chan error, 1)

	go func() { done <- secrets.Delete(ctx, "billing") }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
				and wait_event_type = 'Lock' and query like '-- name: LockSecretForDelete%'
		)`).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)

	require.NoError(t, write.Commit(ctx))
	require.ErrorContains(t, <-done, `secret "billing" is used by reports`)
}

func TestPostgresSecretMetadataTracksCLIUpdates(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	secrets := NewSecretStore(pool, cipher)
	require.NoError(
		t,
		secrets.Set(t.Context(), "billing", "example.test", "first"),
	)

	items, total, err := secrets.ListMetadata(t.Context(), "BILL", 10, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	require.Equal(t, int64(1), items[0].Revision)

	secretID := uuid.UUID(items[0].ID.Bytes)

	raw := strings.Replace(
		testReportDSL,
		`"card_uuid":`,
		`"secret": "billing", "card_uuid":`,
		1,
	)
	reportID := uuid.New()

	_, err = pool.Exec(
		t.Context(),
		`insert into reports(id, name, dsl, archived) values ($1, 'orders', $2, true)`,
		reportID,
		raw,
	)
	require.NoError(t, err)
	require.NoError(
		t,
		secrets.Set(t.Context(), "billing", "example.test", "second"),
	)

	details, err := secrets.Metadata(t.Context(), secretID)
	require.NoError(t, err)
	require.Equal(t, int64(2), details.Revision)
	require.Equal(t, "ctl", details.UpdatedByLogin)
	require.False(t, details.UpdatedByID.Valid)
	require.Len(t, details.Usage, 1)
	require.Equal(t, reportID, details.Usage[0].ReportID)
	require.True(t, details.Usage[0].Archived)

	value, _, err := secrets.Get(t.Context(), "billing")
	require.NoError(t, err)
	require.Equal(t, "second", value)
}

func TestPostgresReportLocksConnectionDependenciesWithOnePoolConnection(
	t *testing.T,
) {
	t.Parallel()

	setup := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	cfg := setup.Config()

	cfg.MaxConns = 1

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	q := sqlcgen.New(pool)
	for _, entry := range []struct {
		kind       connection.Kind
		name       string
		properties string
	}{
		{connection.Prometheus, "metrics", `{"grafana":"dash"}`},
		{connection.Grafana, "dash", `{}`},
	} {
		require.NoError(
			t,
			q.InsertConnection(ctx, sqlcgen.InsertConnectionParams{
				ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
				Name:           entry.name,
				Kind:           string(entry.kind),
				Properties:     []byte(entry.properties),
				UpdatedByLogin: "test",
			}),
		)
	}

	source, err := connection.NewProvider(
		ctx,
		nil,
		q,
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	require.Equal(t, connection.DBMode, source.Mode())

	raw := strings.Replace(
		testReportDSL,
		`"component": "src.http"`,
		`"component": "src.prometheus", "connection": "metrics"`,
		1,
	)

	raw = strings.Replace(
		raw,
		`"card_uuid": "https://example.test/data"`,
		`"query": "up"`,
		1,
	)

	reports := NewReportStore(pool, slog.New(slog.DiscardHandler))
	require.NoError(t, reports.CreateDSL(ctx, []byte(raw), nil, nil, source))

	finder := deps.NewConnectionUsageFinder(q, source)
	usages, err := finder.Find(ctx, connection.Grafana, "dash")
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, "orders", usages[0].ReportName)
	require.Equal(t, []string{"orders"}, usages[0].NodeIDs)

	mismatch := strings.Replace(
		raw,
		`"connection": "metrics"`,
		`"connection": "dash"`,
		1,
	)
	require.ErrorIs(
		t,
		reports.CreateDSL(ctx, []byte(mismatch), nil, nil, source),
		connection.ErrKindMismatch,
	)
}

func TestPostgresConnectionDeleteWaitsForArchivedReference(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	ctx = audit.WithActor(ctx, audit.Actor{
		Login: "integration-test", Method: audit.MethodSession,
	})

	q := sqlcgen.New(pool)
	id, err := connection.NewStore(q, nil).Insert(
		ctx, connection.HTTP, "billing",
		connection.HTTPConfig{BaseURL: "https://example.test/data"},
		connection.Actor{Login: "integration-test"},
	)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(ctx, nil, q, nil, log)
	require.NoError(t, err)

	write, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = write.Rollback(ctx) }()

	reportQueries := q.WithTx(write)
	require.NoError(t, lockNodeConnection(ctx, reportQueries, dsl.Node{
		Component: "src.http", Connection: "billing",
	}))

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
	ctx := audit.WithActor(t.Context(), audit.Actor{
		Login: "integration-test", Method: audit.MethodSession,
	})
	q := sqlcgen.New(pool)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cipher, err := secret.NewCipher(key)
	require.NoError(t, err)

	connections := connection.NewStore(q, cipher)
	actor := connection.Actor{Login: "integration-test"}

	_, err = connections.Insert(ctx, connection.Grafana, "seed",
		connection.GrafanaConfig{URL: "https://example.test"}, actor)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	source, err := connection.NewProvider(ctx, nil, q, cipher, log)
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
