package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/models"
	"support_bot/internal/service"
	"support_bot/internal/shareddelivery"
	"support_bot/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

const (
	importXUI = `{ "z": [1,   2], "a" : {"x":true} }`
)

func TestPostgresCtlApplyBatch(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := service.NewReportWriter(pool, nil, nil)
	ctx := audit.WithActor(t.Context(), ctlActor())
	folder := t.TempDir()

	writeReport := func(name, cron string) string {
		t.Helper()

		fields := `"crons":[{"name":"daily","cron":"` + cron + `","is_active":true}],`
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

	err := applyReportFiles(ctx, writer, []string{first, second, third}, &out)
	require.ErrorContains(t, err, "daily")
	require.Contains(t, out.String(), first)
	require.Contains(t, out.String(), third)
	require.Contains(t, out.String(), "выключен")
	require.ErrorContains(t, err, second)

	var names []string

	err = pool.QueryRow(ctx, `
		select array_agg(r.name order by r.name)
		from reports r
		join report_versions v on v.report_id = r.id and v.version = 1
		where not r.active and not r.all_access and (r.dsl->>'active')::boolean = false
	`).Scan(&names)
	require.NoError(t, err)
	require.Equal(t, []string{"first", "third"}, names)

	var xui string

	err = pool.QueryRow(ctx, "select dsl->'x-ui' from reports where name = 'first'").
		Scan(&xui)
	require.NoError(t, err)
	require.JSONEq(t, importXUI, xui)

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

func TestPostgresCtlApplySharedRecipients(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := service.NewReportWriter(pool, nil, nil)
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
		`"card_uuid": "https://example.test/data"`,
	).Replace(dslExample)
}
