package handlers

import (
	"context"
	legacy "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"
	"time"

	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/exploration"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type tableInput struct {
	Kind          connection.Kind `json:"kind"`
	Table         string          `json:"table"`
	ExplorationID jsontext.Value  `json:"exploration_id"`
}

func explorationTable(
	body jsontext.Value,
	datasets *service.DatasetManager,
	dashboards *service.DashboardManager,
	runs *store.RunStore,
	artifacts *artifact.Store,
	actor auth.Principal,
) (exploration.SQLRequest, jsontext.Value, bool) {
	var (
		header tableInput
		req    exploration.SQLRequest
	)

	if json.Unmarshal(body, &header) != nil {
		return req, nil, false
	}

	if header.Kind == "dashboard" {
		return explorationPanel(body, dashboards)
	}

	if strings.TrimSpace(header.Table) == "" ||
		strings.ContainsRune(header.Table, 0) {
		return req, nil, false
	}

	req.Kind, req.Table = header.Kind, header.Table

	strict := json.RejectUnknownMembers(true)

	switch header.Kind {
	case connection.Postgres:
		var input struct {
			tableInput

			Connection string `json:"connection"`
			Schema     string `json:"schema"`
		}

		if json.Unmarshal(body, &input, strict) != nil {
			return req, nil, false
		}

		req.Connection, req.Schema = input.Connection, input.Schema

		return req, header.ExplorationID, req.Valid()

	case connection.Jira, connection.Metabase, connection.AppMetrica,
		connection.Prometheus, connection.Grafana, connection.Zabbix, connection.HTTP:
		var input struct {
			tableInput

			Connection string         `json:"connection"`
			Params     jsontext.Value `json:"params"`
		}

		if json.Unmarshal(body, &input, strict) != nil {
			return req, nil, false
		}

		req.Connection = input.Connection

		params, ok := decodeStringParams(input.Params)

		req.Params = params

		return req, header.ExplorationID, ok && req.ValidApplication()

	case "dataset":
		var input struct {
			tableInput

			ID      *uuid.UUID     `json:"dataset_id"`
			Version int32          `json:"version"`
			Params  jsontext.Value `json:"dataset_params"`
		}

		if json.Unmarshal(body, &input, strict) != nil || input.ID == nil ||
			input.Version < 1 || input.Params != nil &&
			(input.Params.Kind() != '{' || json.Unmarshal(input.Params, &req.DatasetParams) != nil) {
			return req, nil, false
		}

		req.DatasetID, req.Version = input.ID, new(int(input.Version))

		query := service.DatasetQuery{
			Table:   req.Table,
			Version: req.Version,
			Params:  req.DatasetParams,
		}

		req.ReadTable = func(ctx context.Context, rows int64) (exploration.TableData, error) {
			data, publications, err := datasets.QueryForExploration(
				ctx,
				*input.ID,
				query,
				rows,
			)
			if err != nil {
				return exploration.TableData{}, err
			}

			return exploration.TableData{
				Table:    &table.Table{Columns: data.Columns, Rows: data.Rows},
				Datasets: publications,
				Warning:  data.Warning,
			}, nil
		}

	case "run":
		var input struct {
			tableInput

			RunID      *uuid.UUID `json:"run_id"`
			ArtifactID *uuid.UUID `json:"artifact_id"`
		}

		if json.Unmarshal(body, &input, strict) != nil || input.RunID == nil ||
			input.ArtifactID == nil {
			return req, nil, false
		}

		req.RunID, req.ArtifactID = input.RunID, input.ArtifactID

		filter := sqlcgen.GetRunArtifactForDownloadParams{
			RunID:      pgtype.UUID{Bytes: *input.RunID, Valid: true},
			ArtifactID: pgtype.UUID{Bytes: *input.ArtifactID, Valid: true},
			AccountID:  pgtype.UUID{Bytes: actor.AccountID, Valid: true},
			Privileged: auth.IsEditorOrAdmin(actor),
		}

		req.ReadTable = func(ctx context.Context, rows int64) (exploration.TableData, error) {
			data, err := readRunTable(
				ctx,
				runs,
				artifacts,
				filter,
				header.Table,
				rows,
			)

			return exploration.TableData{Table: data}, err
		}

	default:
		return req, nil, false
	}

	return req, header.ExplorationID, true
}

func readRunTable(
	ctx context.Context,
	runs *store.RunStore,
	artifacts *artifact.Store,
	filter sqlcgen.GetRunArtifactForDownloadParams,
	name string,
	rows int64,
) (*table.Table, error) {
	row, err := runs.ArtifactForDownload(ctx, filter)
	if err != nil {
		return nil, err
	}

	if !row.ID.Valid || row.Format != artifact.TableFormat || row.Name != name {
		return nil, models.ErrNotFound
	}

	file, err := artifacts.Open(sqlcgen.Artifact{
		ID:        row.ID,
		RunID:     filter.RunID,
		SizeBytes: row.SizeBytes,
		ExpiresAt: row.ExpiresAt,
	}, time.Now())
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return artifact.ReadTable(ctx, file, rows)
}

var panelIdentifier = regexp.MustCompile(dsl.NodeIDPattern)

func explorationPanel(
	body jsontext.Value,
	dashboards *service.DashboardManager,
) (exploration.SQLRequest, jsontext.Value, bool) {
	var (
		req   exploration.SQLRequest
		input struct {
			Kind          connection.Kind              `json:"kind"`
			ExplorationID jsontext.Value               `json:"exploration_id"`
			ID            *uuid.UUID                   `json:"dashboard_id"`
			Version       int                          `json:"version"`
			Panel         string                       `json:"panel_id"`
			Filters       map[string]legacy.RawMessage `json:"filters"`
			Repeat        jsontext.Value               `json:"repeat"`
		}
	)

	strict := json.RejectUnknownMembers(true)

	if json.Unmarshal(body, &input, strict) != nil || input.ID == nil ||
		input.Version < 1 ||
		!panelIdentifier.MatchString(input.Panel) ||
		input.Filters == nil {
		return req, nil, false
	}

	if input.Repeat != nil {
		var repeat service.DashboardRepeat

		if json.Unmarshal(input.Repeat, &repeat, strict) != nil ||
			!panelIdentifier.MatchString(repeat.ID) ||
			repeat.Value == nil {
			return req, nil, false
		}

		req.Repeat = &repeat
	}

	req.Kind, req.Table, req.PanelID = input.Kind, input.Panel, input.Panel
	req.DashboardID, req.Version, req.Filters = input.ID, &input.Version, input.Filters

	query := service.DashboardQuery{Values: input.Filters, Repeat: req.Repeat}

	req.ReadTable = func(ctx context.Context, rows int64) (exploration.TableData, error) {
		panel, publication, err := dashboards.ExplorePanel(
			ctx,
			*input.ID,
			int64(input.Version),
			input.Panel,
			query,
		)
		if err != nil {
			return exploration.TableData{}, err
		}

		data := *panel.Data

		data.Rows = data.Rows[:min(int64(len(data.Rows)), rows)]

		return exploration.TableData{
			Table:     &data,
			Dashboard: &publication,
			Warning:   panel.Warning,
		}, nil
	}

	return req, input.ExplorationID, true
}
