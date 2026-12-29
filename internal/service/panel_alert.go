package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"

	"prism/internal/alert"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type panelState struct {
	Checked time.Time            `json:"checked"`
	Since   time.Time            `json:"since"`
	Active  bool                 `json:"active"`
	Sent    map[string]time.Time `json:"sent"`
}

var errPanelData = errors.New("invalid panel alert data")

func (s *panelState) evaluate(
	panel DashboardPanelResult,
	c alert.PanelCondition,
	tick time.Time,
) (string, error) {
	if panel.Error != "" || panel.Data == nil {
		return "", errPanelData
	}

	column := slices.IndexFunc(
		panel.Data.Columns,
		func(col table.Column) bool { return col.Name == c.Column },
	)
	if column < 0 && len(panel.Data.Rows) > 0 {
		return "", errPanelData
	}

	hasData := false
	for _, row := range panel.Data.Rows {
		if column >= len(row) {
			return "", errPanelData
		}

		var comparison int

		switch v := row[column].(type) {
		case nil:
			continue
		case int64:
			comparison = new(
				big.Float,
			).SetInt64(v).
				Cmp(big.NewFloat(*c.Threshold))

		case float64:
			if math.IsInf(v, 0) || math.IsNaN(v) {
				return "", errPanelData
			}

			comparison = cmp.Compare(v, *c.Threshold)

		default:
			return "", errPanelData
		}

		hasData = true

		if c.Operator == "gt" && comparison > 0 ||
			c.Operator == "lt" && comparison < 0 {
			if s.Since.IsZero() {
				s.Since = tick
			}

			duration := time.Duration(*c.DurationMinutes) * time.Minute
			if tick.Sub(s.Since) < duration {
				return "", nil
			}

			s.Active = true

			return "threshold", nil
		}
	}

	s.Since = time.Time{}
	if !hasData {
		s.Active = true

		return "no_data", nil
	}

	if s.Active {
		s.Active = false

		return "recovered", nil
	}

	return "", nil
}

func (s *panelState) reserve(event string, minutes int32) bool {
	if event == "recovered" {
		return true
	}

	if s.Checked.Sub(s.Sent[event]) < time.Duration(minutes)*time.Minute {
		return false
	}

	if s.Sent == nil {
		s.Sent = make(map[string]time.Time)
	}

	s.Sent[event] = s.Checked

	return true
}

// RunPanelAlerts проверяет опубликованные панели у владельца очереди.
func (m *DashboardManager) RunPanelAlerts(
	ctx context.Context,
	p *alert.Processor,
	origin string,
) {
	if origin == "" {
		return
	}

	runMinutes(ctx, func(ctx context.Context, tick time.Time) {
		rows, err := m.q.ListPanelAlerts(ctx)
		if err != nil {
			m.log.ErrorContext(ctx, "cannot load panel alerts")

			return
		}

		for _, row := range rows {
			if ctx.Err() != nil {
				return
			}

			if err := m.checkPanelAlert(ctx, p, origin, row, tick); err != nil {
				m.log.ErrorContext(
					ctx,
					"panel alert check failed",
					"rule_id",
					uuid.UUID(row.ID.Bytes),
				)
			}
		}
	})
}

func (m *DashboardManager) checkPanelAlert(
	ctx context.Context,
	p *alert.Processor,
	origin string,
	row sqlcgen.ListPanelAlertsRow,
	tick time.Time,
) error {
	loc := m.datasets.snapshots.Location
	schedule, err := models.ParseCron(row.Expression)

	if err != nil ||
		!schedule.Next(tick.Add(-time.Minute).In(loc)).Equal(tick) {
		return err
	}

	if leaseErr := runqueue.CheckLease(ctx, m.q); leaseErr != nil {
		return leaseErr
	}

	stamp := pgtype.Timestamptz{Time: tick, Valid: true}
	raw, err := m.q.ClaimPanelAlert(
		ctx,
		sqlcgen.ClaimPanelAlertParams{
			RuleID:   row.ID,
			Revision: row.Revision,
			Tick:     stamp,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}

	if err != nil {
		return err
	}

	var state panelState

	if decodeErr := json.Unmarshal(raw, &state); decodeErr != nil {
		return decodeErr
	}

	// Пропущенная или неудачная проверка прерывает выдержку.
	if state.Checked.IsZero() ||
		!schedule.Next(state.Checked.In(loc)).Equal(tick) {
		state.Since = time.Time{}
	}

	state.Checked = tick

	var condition alert.PanelCondition

	if decodeErr := json.Unmarshal(row.Panel, &condition); decodeErr != nil {
		return decodeErr
	}

	if condition.Threshold == nil || condition.DurationMinutes == nil ||
		len(row.ScopeIds) != 1 {
		return errPanelData
	}

	ctx, cancel := context.WithTimeout(ctx, m.datasets.timeout)

	defer cancel()

	author, _, err := auth.ReadRunAuthor(ctx, m.q, row.OwnerID)
	if err != nil {
		return err
	}

	ctx = auth.WithPrincipal(ctx, author)

	input := DashboardDelivery{
		CronID:      condition.CronID,
		RecipientID: row.RecipientID.Bytes,
	}

	recipient, err := dashboardDeliveryRecipient(ctx, m.q, input)
	if err != nil {
		return err
	}

	id := uuid.UUID(row.ScopeIds[0].Bytes)

	result, err := m.ExecuteFiltered(
		ctx,
		id,
		DashboardQuery{alert: true, Panels: []string{condition.ID}},
	)
	if err != nil {
		return err
	}

	event, err := state.evaluate(result.Panels[condition.ID], condition, tick)
	if err != nil {
		return err
	}

	notify := slices.Contains(row.Events, event) &&
		state.reserve(event, row.CooldownMinutes)

	saved, err := json.Marshal(state)
	if err != nil {
		return err
	}

	n, err := m.q.SavePanelAlert(
		ctx,
		sqlcgen.SavePanelAlertParams{
			RuleID:   row.ID,
			Revision: row.Revision,
			Tick:     stamp,
			State:    saved,
		},
	)
	if err != nil || n == 0 || !notify {
		return err
	}

	ctx = m.guardDashboardSend(
		ctx,
		row.OwnerID,
		input,
		recipient,
		result,
		func(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
			return q.CheckPanelAlert(
				ctx,
				sqlcgen.CheckPanelAlertParams{
					ID:         row.ID,
					Revision:   row.Revision,
					OwnerID:    row.OwnerID,
					Expression: row.Expression,
					Tick:       stamp,
				},
			)
		},
	)

	link := fmt.Sprintf(
		"%s/dashboards/%s?panel=%s",
		strings.TrimRight(origin, "/"),
		id,
		url.QueryEscape(condition.ID),
	)
	p.Panel(ctx, recipient, row.Name, event, link)

	return nil
}

// ValidateAlertColumn сверяет тип колонки до записи правила, вне транзакции изменения.
func (m *DashboardManager) ValidateAlertColumn(
	ctx context.Context,
	id uuid.UUID,
	panel, column string,
) (func(*sqlcgen.Queries) error, error) {
	result, err := m.ExecuteFiltered(
		ctx,
		id,
		DashboardQuery{alert: true, Panels: []string{panel}},
	)
	if err == nil {
		data := result.Panels[panel].Data
		if data != nil &&
			slices.ContainsFunc(data.Columns, func(c table.Column) bool {
				return c.Name == column &&
					(c.Type == table.Integer || c.Type == table.Number)
			}) {
			return result.recheck, nil
		}
	}

	return nil, &alert.RuleValidationError{
		Path:    "/scope/panel/column",
		Code:    "invalid_column",
		Message: "select an available numeric panel column",
	}
}
