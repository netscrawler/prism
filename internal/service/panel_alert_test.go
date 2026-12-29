package service

import (
	"context"
	"testing"
	"time"

	"prism/internal/alert"
	"prism/internal/delivery/guard"
	"prism/internal/export/table"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPanelAlert(t *testing.T) {
	t.Parallel()

	c := alert.PanelCondition{
		Column:          "n",
		Operator:        "gt",
		Threshold:       new(1.0),
		DurationMinutes: new(int32(2)),
	}
	data := &table.Table{
		Columns: []table.Column{{Name: "n", Type: table.Integer}},
	}

	var state panelState

	tick := time.Now()

	for i, step := range []struct {
		value any
		event string
	}{
		{2.1, ""}, {nil, "no_data"}, {int64(2), ""}, {2.1, ""}, {3.0, "threshold"}, {1.0, "recovered"}, {1.0, ""},
	} {
		data.Rows = [][]any{{step.value}, {nil}}

		event, err := state.evaluate(
			DashboardPanelResult{Data: data},
			c,
			tick.Add(time.Duration(i)*time.Minute),
		)
		require.NoError(t, err)
		require.Equal(t, step.event, event)
	}

	c.Threshold = new(9007199254740992.0)
	c.DurationMinutes = new(int32(0))
	data.Rows = [][]any{{int64(9007199254740993)}}

	large, err := state.evaluate(DashboardPanelResult{Data: data}, c, tick)
	require.NoError(t, err)
	require.Equal(t, "threshold", large)

	c.Threshold = new(1.0)
	c.Operator = "lt"
	c.DurationMinutes = new(int32(0))
	data.Rows = [][]any{{2.0}, {0.5}}

	event, err := state.evaluate(DashboardPanelResult{Data: data}, c, tick)
	require.NoError(t, err)
	require.Equal(t, "threshold", event)

	_, err = state.evaluate(DashboardPanelResult{Error: "failed"}, c, tick)
	require.Error(t, err)

	data.Columns[0].Name = "other"
	_, err = state.evaluate(DashboardPanelResult{Data: data}, c, tick)
	require.Error(t, err)
}

func TestPostgresPanelAlert(t *testing.T) {
	t.Parallel()

	f, m, id, input := newDashboardDeliveryFixture(
		t,
		`{"schema_version":2,"nodes":[{"id":"orders","component":"src.postgres","connection":"pg","properties":{"query":"select 1"}}],"panels":[{"id":"a","source":{"scope":"shared","node":"orders","table":"orders"}}],"items":[{"panel":"a"}]}`,
	)
	actor := accessActor(f.owner)
	chat := uuid.New()

	f.exec(
		"insert into dashboard_sources(dashboard_id,connection_id) select $1,id from connections where name='pg'",
		id,
	)
	f.exec(
		"insert into chats(public_id,chat_id,type,ch_type) values ($1,123,'group','tg')",
		chat,
	)
	f.exec(
		"update recipients set type='tg',chat_id=(select id from chats where public_id=$1),remote_path=null where public_id=$2",
		chat,
		input.RecipientID,
	)
	f.exec("update delivery_access set owner_id=$1 where id=$2", actor, chat)
	f.exec("update accounts set role='admin' where id=$1", actor)

	f.collector.release <- nil

	_, invalid := m.ValidateAlertColumn(f.owner, id, "a", "missing")
	require.ErrorAs(t, invalid, new(*alert.RuleValidationError))

	f.collector.release <- nil

	rules := alert.NewRuleStore(m.pool, m.log, m.ValidateAlertColumn)
	settings := alert.RuleInput{
		Name:      "orders",
		Enabled:   new(true),
		Recipient: input.RecipientID,
		Events:    []string{"threshold", "recovered"},
		Scope: alert.Scope{
			Kind: "panel",
			IDs:  []uuid.UUID{id},
			Panel: &alert.PanelCondition{
				ID:              "a",
				Column:          "id",
				Operator:        "lt",
				Threshold:       new(6.0),
				DurationMinutes: new(int32(1)),
				CronID:          input.CronID,
			},
		},
	}
	rule, err := rules.Create(f.owner, settings)
	require.NoError(t, err)

	ctx := t.Context()
	rows, err := m.q.ListPanelAlerts(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	var messages []string

	revoke := false
	processor := alert.New(
		m.pool,
		func(ctx context.Context, _ models.Recipient, text string) error {
			if revoke {
				f.exec("update accounts set disabled=true where id=$1", actor)
			}

			return guard.Attempt(ctx, true, func(context.Context) error {
				messages = append(messages, text)

				return nil
			})
		},
		m.log,
	)
	tick := time.Now().Truncate(time.Minute)
	check := func() {
		t.Helper()
		require.NoError(
			t,
			m.checkPanelAlert(
				ctx,
				processor,
				"https://prism.example",
				rows[0],
				tick,
			),
		)
	}

	for i := range 5 {
		f.collector.release <- nil

		tick = tick.Add(time.Minute)
		revoke = i == 3

		check()
		check()

		if revoke {
			f.exec("update accounts set disabled=false where id=$1", actor)
		}
	}

	require.Len(t, messages, 1)
	require.Contains(
		t,
		messages[0],
		"https://prism.example/dashboards/"+id.String()+"?panel=a",
	)
	require.EqualValues(t, 7, f.collector.calls.Load())

	settings.Enabled = new(false)
	_, err = rules.Update(f.owner, rule.ID, rule.Revision, settings)
	require.NoError(t, err)
	require.EqualValues(t, 7, f.collector.calls.Load())

	rows, err = m.q.ListPanelAlerts(ctx)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestEmptyPanelAlert(t *testing.T) {
	t.Parallel()

	for _, rows := range [][]map[string]any{nil, {{"n": nil}}} {
		data, err := table.FromMaps(rows, nil)
		require.NoError(t, err)

		var state panelState

		event, err := state.evaluate(
			DashboardPanelResult{Data: data},
			alert.PanelCondition{Column: "n"},
			time.Now(),
		)
		require.NoError(t, err)
		require.Equal(t, "no_data", event)
	}
}
