package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/models"
	"support_bot/internal/service"
	"support_bot/internal/shareddelivery"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

const (
	importXUI = `{ "z": [1,   2], "a" : {"x":true} }`
)

func TestPostgresCtlApplyBatch(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := service.NewReportWriter(pool, nil)
	ctx := audit.WithActor(t.Context(), ctlActor())
	folder := t.TempDir()

	writeReport := func(name, cron string) string {
		t.Helper()

		fields := `"crons":[{"name":"weekly","cron":"0 9 * * 1"},
			{"name":"daily","cron":"` + cron + `","is_active":true}],`
		if name == "second" {
			fields += `"recipients":[{"name":"rollback","type":"email","email":{"dest":["ops@example.test"],"subject":"Orders"}}],`
		}

		raw := importReportDSL(name, fields)
		file := filepath.Join(folder, name+".json")
		require.NoError(t, os.WriteFile(file, []byte(raw), 0o600))

		return file
	}

	first := writeReport("first", "0 9 * * *")
	second := writeReport("second", "0 10 * * *")
	third := writeReport("third", "0 9 * * *")

	var out bytes.Buffer

	q := sqlcgen.New(pool)
	before, err := q.GetSchedulerState(ctx)
	require.NoError(t, err)

	invalid := writeReport("invalid", "@daily")

	err = applyReportFiles(ctx, writer, []string{invalid}, &out)
	require.ErrorAs(t, err, new(*shareddelivery.ValidationError))

	failed, err := q.GetSchedulerState(ctx)
	require.NoError(t, err)
	require.Equal(t, before.DesiredRevision, failed.DesiredRevision)

	crons, err := q.CountCrons(ctx, "")
	require.NoError(t, err)
	require.Zero(t, crons)

	err = applyReportFiles(ctx, writer, []string{first, second, third}, &out)
	require.ErrorIs(t, err, shareddelivery.ErrKeyConflict)
	require.ErrorContains(t, err, "daily")
	require.Contains(t, out.String(), first)
	require.Contains(t, out.String(), third)
	require.Contains(t, out.String(), "выключен")
	require.ErrorContains(t, err, second)

	saved, err := q.GetSchedulerState(ctx)
	require.NoError(t, err)
	require.Equal(t, before.DesiredRevision+2, saved.DesiredRevision)

	var names, urls []string

	err = pool.QueryRow(ctx, `
		select array_agg(r.name order by r.name),
		       array_agg(r.dsl #>> '{nodes,0,properties,card_uuid}' order by r.name)
		from reports r
		join report_versions v on v.report_id = r.id and v.version = 1
		where not r.active and not r.all_access and (r.dsl->>'active')::boolean = false
		  and r.dsl::text = v.dsl::text
		  and (select array_agg(c.name::text order by c.name)
		       from report_crons rc join crons c on c.id = rc.cron_id
		       where rc.report_id = r.id) = array['daily', 'weekly']
	`).Scan(&names, &urls)
	require.NoError(t, err)
	require.Equal(t, []string{"first", "third"}, names)
	require.Equal(
		t,
		[]string{"https://example.test/first", "https://example.test/third"},
		urls,
	)

	var xui []byte

	err = pool.QueryRow(ctx, "select dsl->'x-ui' from reports where name = 'first'").
		Scan(&xui)
	require.NoError(t, err)
	require.True(
		t,
		bytes.Equal([]byte(importXUI), xui),
		"импорт изменил байты x-ui: %s",
		xui,
	)

	var rolledBackRecipients int

	err = pool.QueryRow(ctx, "select count(*) from recipients").
		Scan(&rolledBackRecipients)
	require.NoError(t, err)
	require.Zero(t, rolledBackRecipients)

	var audited int

	err = pool.QueryRow(ctx, `
		select count(*) from audit_events where action = 'report.create' and method = 'ctl'
		  and actor_id is null and actor_login like 'system:%' and request_id <> ''
		  and details = '{}'::jsonb
	`).Scan(&audited)
	require.NoError(t, err)
	require.Equal(t, 2, audited)

	again := writeReport("FIRST", "0 9 * * *")

	err = applyReportFiles(ctx, writer, []string{again}, &out)
	require.ErrorIs(t, err, models.ErrAlreadyExist)
	require.ErrorContains(t, err, again)

	ignored := filepath.Join(folder, "README.md")
	require.NoError(t, applyReportFiles(ctx, writer, []string{ignored}, &out))
	require.Contains(t, out.String(), "Skipping file "+ignored)
}

func TestPostgresCtlImportLocksConnectionDependencies(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx, cancel := context.WithTimeout(
		audit.WithActor(t.Context(), ctlActor()), 5*time.Second,
	)

	defer cancel()

	_, err := pool.Exec(ctx, `
		insert into connections(id, name, kind, properties, updated_by_login) values
		  ($1, 'metrics', 'prometheus', '{"grafana":"dash"}', 'test'),
		  ($2, 'dash', 'grafana', '{}', 'test')`, uuid.New(), uuid.New())
	require.NoError(t, err)

	raw := strings.NewReplacer(
		"src.postgres", "src.prometheus",
		"analytics", "metrics",
		"select 1 as order_id", "up",
	).Replace(dslExample)

	// Импорт использует одно соединение. Внешняя транзакция удерживает блокировки
	// после возврата Import, пока второе соединение пытается изменить обе строки.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	writer := service.NewReportWriter(tx, nil)
	mismatch := strings.Replace(raw, "metrics", "dash", 1)

	var invalid *service.ReportValidationError

	require.ErrorAs(t, writer.Import(ctx, []byte(mismatch), nil, nil), &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "connection_kind_mismatch", invalid.Result.Fields[0].Code)
	require.NoError(t, writer.Import(ctx, []byte(raw), nil, nil))

	for _, name := range []string{"metrics", "dash"} {
		_, err = pool.Exec(
			ctx,
			"select id from connections where name = $1 for update nowait",
			name,
		)

		var conflict *pgconn.PgError

		require.ErrorAs(t, err, &conflict, name)
		require.Equal(t, "55P03", conflict.Code, name)
	}

	require.NoError(t, tx.Commit(ctx))

	q := sqlcgen.New(pool)
	row, err := q.GetAnyReportRowByName(ctx, "orders")
	require.NoError(t, err)
	require.Equal(t, raw, string(row.Dsl))

	finder := deps.NewConnectionUsageFinder(q)
	usages, err := finder.Find(ctx, connection.Grafana, "dash")
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, "orders", usages[0].ReportName)
	require.Equal(t, []string{"orders"}, usages[0].NodeIDs)
}

func TestPostgresCtlApplySharedRecipients(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := service.NewReportWriter(pool, nil)
	ctx := audit.WithActor(t.Context(), ctlActor())
	folder := t.TempDir()

	writeReport := func(name, recipient string) string {
		t.Helper()

		raw := importReportDSL(name, `"recipients":[`+recipient+`],`)
		file := filepath.Join(folder, name+".json")
		require.NoError(t, os.WriteFile(file, []byte(raw), 0o600))

		return file
	}

	const (
		email = `{"name":"ops","type":"email","config":{"count":12,"key":true},"email":{"dest":["ops@example.test"],"subject":"Orders"}}`
		chat  = `{"name":"tg","type":"tg","thread_id":5,"chat":{"chat_id":123,"ch_type":"tg","type":"group","title":"Operations","is_active":true}}`
	)

	equivalent := strings.Replace(
		email,
		`"count":12,"key":true`,
		`"key":true,"count":12.0`,
		1,
	)
	first := writeReport("first", email+","+chat)
	second := writeReport("second", equivalent+","+chat)
	changedRecipient := writeReport(
		"changed-recipient",
		strings.Replace(email, "Orders", "Other", 1),
	)
	changedChat := writeReport(
		"changed-chat",
		strings.Replace(chat, "Operations", "Other", 1),
	)
	changedConfig := writeReport(
		"changed-config",
		strings.Replace(email, "true", "false", 1),
	)

	var out bytes.Buffer

	err := applyReportFiles(ctx, writer, []string{first, second}, &out)
	require.NoError(t, err)

	err = applyReportFiles(
		ctx,
		writer,
		[]string{changedRecipient, changedChat, changedConfig},
		&out,
	)
	require.ErrorIs(t, err, shareddelivery.ErrKeyConflict)
	require.ErrorContains(t, err, `recipient "ops"`)
	require.ErrorContains(t, err, "chat tg/123")

	var entities []int

	err = pool.QueryRow(ctx, `
		select array[(select count(*) from reports), (select count(*) from recipients),
		   (select count(*) from chats), (select count(*) from email_templates)]`).Scan(&entities)
	require.NoError(t, err)
	require.Equal(t, []int{2, 2, 1, 1}, entities)
}

func importReportDSL(name, fields string) string {
	return strings.NewReplacer(
		`"name": "orders",`,
		`"name": "`+name+`", "active": true, "x-ui":`+importXUI+`,`+fields,
		`"component": "src.postgres",`,
		`"component": "src.http",`,
		`"connection": "analytics",`,
		"",
		`"query": "select 1 as order_id"`,
		`"card_uuid": "https://example.test/`+name+`"`,
	).Replace(dslExample)
}
