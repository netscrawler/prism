package service

import (
	"testing"

	"prism/internal/auth"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func newDashboardDeliveryFixture(
	t *testing.T,
	definition string,
) (datasetQueryFixture, *DashboardManager, uuid.UUID, DashboardDelivery) {
	t.Helper()

	f := newDatasetQueryFixture(t)
	m := NewDashboardManager(f.manager.pool, f.manager.log, f.manager, nil)
	id := uuid.New()
	actor := accessActor(f.owner)
	input := DashboardDelivery{
		CronID:      uuid.New(),
		RecipientID: uuid.New(),
		Snapshot:    DashboardExportRequest{Version: 1, Format: "html"},
	}

	f.exec(
		"insert into dashboards(id,owner_id,name,description,draft) values ($1,$2,'test','','{}')",
		id,
		actor,
	)
	f.exec(
		"insert into dashboard_publications(dashboard_id,version,name,description,definition,dataset_ids,author_id) values ($1,1,'test','',$2,'{}',$3)",
		id,
		definition,
		actor,
	)
	f.exec(
		"insert into crons(public_id,name,cron,is_active) values ($1,'every minute','* * * * *',true)",
		input.CronID,
	)
	f.exec(
		"insert into recipients(public_id,name,type,remote_path) values ($1,'outbox','smb','reports')",
		input.RecipientID,
	)
	f.exec(
		"update delivery_access set owner_id=$1 where id in ($2,$3)",
		actor,
		input.CronID,
		input.RecipientID,
	)

	return f, m, id, input
}

func TestPostgresDashboardDeliverySettings(t *testing.T) {
	t.Parallel()

	f, m, id, input := newDashboardDeliveryFixture(
		t,
		`{"schema_version":2,"panels":[{"id":"note","static":{"kind":"text","content":"Hello"}}],"items":[{"panel":"note"}]}`,
	)
	require.NoError(t, m.SetDelivery(f.owner, id, input))

	got, err := m.GetDelivery(f.owner, id)
	require.NoError(t, err)
	require.Equal(t, &input, got)
	f.exec(
		"insert into dashboard_grants(dashboard_id,account_id,level) values ($1,$2,'export')",
		id,
		accessActor(f.viewer),
	)

	got, err = m.GetDelivery(f.viewer, id)
	require.NoError(t, err)
	require.Nil(t, got)
	require.ErrorIs(
		t,
		m.SetDelivery(f.viewer, id, input),
		auth.ErrPermissionDenied,
	)
	require.ErrorIs(t, m.DeleteDelivery(f.viewer, id), auth.ErrPermissionDenied)

	got, err = m.GetDelivery(f.owner, id)
	require.NoError(t, err)
	require.Equal(t, &input, got)

	input.Snapshot.Format = "csv"
	require.ErrorAs(
		t,
		m.SetDelivery(f.owner, id, input),
		new(*auth.ValidationError),
	)

	input.Snapshot.Format = "html"
	f.exec("update delivery_access set owner_id=null where id=$1", input.CronID)
	require.ErrorIs(
		t,
		m.SetDelivery(f.owner, id, input),
		auth.ErrPermissionDenied,
	)
	require.NoError(t, m.DeleteDelivery(f.owner, id))

	got, err = m.GetDelivery(f.owner, id)
	require.NoError(t, err)
	require.Nil(t, got)

	f.exec(
		"update delivery_access set owner_id=$1 where id=$2",
		accessActor(f.owner),
		input.CronID,
	)
	require.NoError(t, m.SetDelivery(f.owner, id, input))
	require.NoError(t, m.Archive(f.owner, id, 1))

	rows, err := m.q.ListDashboardDeliveries(f.owner)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestPostgresDashboardDeliveryChat(t *testing.T) {
	t.Parallel()

	f, m, _, input := newDashboardDeliveryFixture(t, "{}")
	chat := uuid.New()
	f.exec(
		"insert into chats(public_id,chat_id,type,ch_type) values ($1,123,'group','tg')",
		chat,
	)
	f.exec(
		"update recipients set type='tg',chat_id=(select id from chats where public_id=$1),thread_id=99,remote_path=null where public_id=$2",
		chat,
		input.RecipientID,
	)

	_, err := dashboardDeliveryRecipient(f.owner, m.q, input)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	// Уведомления используют доступ к получателю без отдельного доступа к чату.
	_, err = dashboardDeliveryRecipient(
		f.owner,
		m.q,
		DashboardDelivery{CronID: input.CronID, RecipientID: input.RecipientID},
	)
	require.NoError(t, err)
	f.exec(
		"update delivery_access set owner_id=$1 where id=$2",
		accessActor(f.owner),
		chat,
	)

	recipient, err := dashboardDeliveryRecipient(f.owner, m.q, input)
	require.NoError(t, err)
	require.Equal(
		t,
		models.RecipientType(models.TelegramRecipient),
		recipient.Type,
	)
	require.EqualValues(t, 123, recipient.Chat.ChatID)
	require.Equal(t, 99, *recipient.ThreadID)
	f.exec(
		"update recipients set need_delete_after_end_of_day=true where public_id=$1",
		input.RecipientID,
	)

	_, err = dashboardDeliveryRecipient(f.owner, m.q, input)
	require.ErrorAs(t, err, new(*auth.ValidationError))
}
