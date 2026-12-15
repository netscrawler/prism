package store

import (
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"

	"github.com/stretchr/testify/require"
)

func TestPostgresSharedEntityDependencies(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		insert into chats (id, chat_id, type, ch_type, public_id) values
			(1, 100, 'group', 'tg', '40000000-0000-0000-0000-000000000001'), (2, 100, 'group', 'max', '40000000-0000-0000-0000-000000000002');
		insert into recipients (id, name, chat_id, type, public_id) values
			(1, 'first', 1, 'tg', '40000000-0000-0000-0000-000000000003'), (2, 'second', 1, 'tg', '40000000-0000-0000-0000-000000000004'), (3, 'other channel', 2, 'max', '40000000-0000-0000-0000-000000000005');
		insert into crons (id, name, cron, public_id) values (1, 'daily', '0 10 * * *', '40000000-0000-0000-0000-000000000001');
		insert into reports (id, name, dsl, archived) values
			('10000000-0000-0000-0000-000000000001', 'archived', '{}', true),
			('10000000-0000-0000-0000-000000000002', 'other', '{}', false);
		insert into report_recipients (report_id, recipient_id) values
			('10000000-0000-0000-0000-000000000001', 1),
			('10000000-0000-0000-0000-000000000001', 2),
			('10000000-0000-0000-0000-000000000002', 3);
		insert into report_crons (report_id, cron_id) values
			('10000000-0000-0000-0000-000000000001', 1);
	`)
	require.NoError(t, err)

	q := sqlcgen.New(tx)
	recipients, err := deps.RecipientsUsingChat(ctx, q, 1)
	require.NoError(t, err)
	require.Len(t, recipients, 2)
	require.Equal(t, "first", recipients[0].Name)
	require.Equal(t, "second", recipients[1].Name)

	chatReports, err := deps.ReportsUsingChat(ctx, q, 1)
	require.NoError(t, err)
	require.Len(t, chatReports, 1)
	require.Equal(t, "archived", chatReports[0].Name)
	require.True(t, chatReports[0].Archived)

	recipientReports, err := deps.ReportsUsingRecipient(ctx, q, 2)
	require.NoError(t, err)
	require.Len(t, recipientReports, 1)
	require.Equal(t, chatReports[0].ID, recipientReports[0].ID)

	cronReports, err := deps.ReportsUsingCron(ctx, q, 1)
	require.NoError(t, err)
	require.Len(t, cronReports, 1)
	require.Equal(t, chatReports[0].ID, cronReports[0].ID)
}
