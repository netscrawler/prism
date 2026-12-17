package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/export/layout"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DashboardClickID задаёт блок, строку и один из идентификаторов дашборда.
type DashboardClickID struct {
	RunID    uuid.UUID
	ResultID uuid.UUID
	BlockID  string
	RowIndex int32
}

// DashboardClick описывает разрешённое для учётки действие.
type DashboardClick struct {
	Action   string                     `json:"action"`
	ReportID uuid.UUID                  `json:"report_id,omitzero"`
	Params   map[string]json.RawMessage `json:"params,omitzero"`
	URL      string                     `json:"url,omitempty"`
}

// ResolveDashboardClick читает действие и значения из серверной карты результата.
func (r *ReportReader) ResolveDashboardClick(
	ctx context.Context,
	p auth.Principal,
	reportID uuid.UUID,
	nodeID string,
	click DashboardClickID,
) (DashboardClick, error) {
	if !dashboardNodeID.MatchString(nodeID) ||
		click.BlockID == "" || strings.ContainsRune(click.BlockID, 0) || click.RowIndex < 0 ||
		(click.RunID == uuid.Nil) == (click.ResultID == uuid.Nil) {
		return DashboardClick{}, models.ErrNotFound
	}

	saved, err := r.q.GetDashboardClick(ctx, sqlcgen.GetDashboardClickParams{
		ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
		NodeID:   nodeID,
		RunID: pgtype.UUID{
			Bytes: click.RunID,
			Valid: click.RunID != uuid.Nil,
		},
		ResultID: pgtype.UUID{
			Bytes: click.ResultID,
			Valid: click.ResultID != uuid.Nil,
		},
		BlockID:    click.BlockID,
		RowIndex:   click.RowIndex,
		AccountID:  pgtype.UUID{Bytes: p.AccountID, Valid: true},
		Privileged: auth.IsEditorOrAdmin(p),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return DashboardClick{}, models.ErrNotFound
	}

	if err != nil {
		return DashboardClick{}, fmt.Errorf("read dashboard click: %w", err)
	}

	var action layout.OnClick

	if decodeErr := json.Unmarshal(saved.Action, &action); decodeErr != nil {
		return DashboardClick{}, models.ErrNotFound
	}

	var row map[string]json.RawMessage

	if decodeErr := json.Unmarshal(
		saved.RowValues,
		&row,
	); decodeErr != nil ||
		row == nil {
		return DashboardClick{}, models.ErrNotFound
	}

	reply := DashboardClick{Action: action.Action}

	switch action.Action {
	case "url":
		if decodeErr := json.Unmarshal(
			row["url"],
			&reply.URL,
		); decodeErr != nil ||
			!layout.IsClickURL(reply.URL) {
			return DashboardClick{}, models.ErrNotFound
		}

		return reply, nil

	case "filter":
		reply.Params = map[string]json.RawMessage{
			action.Param: row[action.Field],
		}
		err = validateClickParams(saved.Dsl, reply.Params)

	case "open_report":
		target, targetErr := r.dashboardClickTarget(ctx, p, action.Report)
		if targetErr != nil {
			return DashboardClick{}, targetErr
		}

		reply.ReportID = uuid.UUID(target.ID.Bytes)
		if reply.ReportID == reportID {
			return DashboardClick{}, models.ErrNotFound
		}

		reply.Params = make(map[string]json.RawMessage, len(action.Params))

		for name, field := range action.Params {
			reply.Params[name] = row[field]
		}

		err = validateClickParams(target.Dsl, reply.Params)

	default:
		return DashboardClick{}, models.ErrNotFound
	}

	return reply, err
}

func (r *ReportReader) dashboardClickTarget(
	ctx context.Context, p auth.Principal, name string,
) (sqlcgen.GetLKReportRow, error) {
	row, err := r.q.GetAnyReportRowByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetLKReportRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetLKReportRow{}, fmt.Errorf(
			"read dashboard click target: %w",
			err,
		)
	}

	target, err := r.Get(ctx, p, uuid.UUID(row.ID.Bytes))
	if err != nil {
		return sqlcgen.GetLKReportRow{}, err
	}

	if target.Archived || target.Name != name {
		return sqlcgen.GetLKReportRow{}, models.ErrNotFound
	}

	return target, nil
}

func validateClickParams(
	dslBytes []byte,
	values map[string]json.RawMessage,
) error {
	if len(values) == 0 {
		return nil
	}

	definition, err := dsl.Parse(dslBytes)
	if err != nil {
		return fmt.Errorf("read dashboard click report DSL: %w", err)
	}

	declarations := make([]params.Decl, 0, len(values))
	for _, decl := range definition.Parameters {
		if _, ok := values[decl.Name]; ok {
			declarations = append(declarations, decl)
		}
	}

	_, issues := params.Validate(declarations, values)
	if len(issues) == 0 {
		return nil
	}

	fields := make([]dsl.FieldError, 0, len(issues))
	for _, issue := range issues {
		fields = append(fields, dsl.FieldError(issue))
	}

	return &store.RunValidationError{Fields: fields}
}
