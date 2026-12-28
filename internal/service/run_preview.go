package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EnqueuePreview принимает DSL и оставляет результат доступным только автору.
func (a *RunAdmission) EnqueuePreview(
	ctx context.Context, key string, request runqueue.RunRequest,
) (uuid.UUID, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil, auth.ErrInvalidCredentials
	}

	if request.Sample != nil {
		request.Sample.SessionID = p.SessionID
		if p.SessionID == uuid.Nil {
			request.Sample.SessionID = p.TokenID
		}

		if request.Sample.SessionID == uuid.Nil {
			return uuid.Nil, auth.ErrInvalidCredentials
		}
	}

	scope := connection.ScopeFrom(ctx)

	ctx = reportSourceContext(ctx, scope.ReportID, true)
	request.ReportID = scope.ReportID
	request.DraftID = scope.DraftID

	if err := touchReportDraft(ctx, a.pool); err != nil {
		return uuid.Nil, err
	}

	return a.queue.AcceptIdempotent(
		ctx,
		p.AccountID,
		key,
		request,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return auth.CheckMutationPermission(ctx, q, auth.PermReportsWrite)
		},
		func(ctx context.Context, q *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
			return a.acceptPreview(ctx, q, normalized, p.AccountID, p.Login)
		},
	)
}

func (a *RunAdmission) acceptPreview(
	ctx context.Context, q *sqlcgen.Queries, request runqueue.RunRequest,
	accountID uuid.UUID, login string,
) (uuid.UUID, error) {
	// Архив и удаление должны дождаться записи снимка с локальными подключениями.
	if request.ReportID != uuid.Nil {
		id := accessUUID(request.ReportID)
		_, err := q.LockReportForRun(ctx, id)

		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, models.ErrNotFound
		}

		if err != nil {
			return uuid.Nil, err
		}

		policy, err := checkReportPolicy(ctx, q, id, false)
		if err != nil {
			return uuid.Nil, err
		}

		if policy.Archived {
			return uuid.Nil, models.ErrNotFound
		}
	}

	var row sqlcgen.Report

	if err := validateRunDSL(ctx, q, request, &row); err != nil {
		return uuid.Nil, err
	}

	snapshot, err := a.snapshots.Build(
		ctx,
		q,
		row,
		store.RunSnapshotOptions{
			Channel:     runChannelWeb,
			Base:        time.Now(),
			Period:      request.Period,
			Params:      request.Params,
			PreviewNode: request.PreviewNode,
			Sample:      request.Sample,
			SampleRuns:  request.SampleRuns,
		},
	)
	if err != nil {
		return uuid.Nil, err
	}

	if !a.ready() {
		return uuid.Nil, runqueue.ErrExecutorUnavailable
	}

	id, err := a.queue.Enqueue(ctx, q, sqlcgen.Run{
		Kind:     string(models.RunKindPreview),
		Snapshot: snapshot,
		AuthorID: pgtype.UUID{
			Bytes: accountID,
			Valid: true,
		},
		AuthorLogin: &login,
	})
	if err != nil {
		return uuid.Nil, err
	}

	return id, audit.Write(ctx, q, audit.Event{
		Action:     "preview",
		ObjectType: runObjectType,
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
	})
}

func validateRunDSL(
	ctx context.Context,
	q *sqlcgen.Queries,
	request runqueue.RunRequest,
	row *sqlcgen.Report,
) error {
	validate := store.ValidateReportDSL

	var indexes []int

	if request.Scope == "branch" {
		var selection dsl.ValidationResult

		request.DSL, indexes, selection = dsl.PreviewBranch(
			request.DSL,
			request.PreviewNode,
		)

		if !selection.Valid {
			return runDSLValidationError(selection, nil)
		}

		validate = store.ValidateBranchDSL
	}

	report, validation, err := validate(request.DSL)
	if err != nil {
		return err
	}

	if validation.Valid && request.SampleRuns != nil {
		if request.Sample == nil || request.Sample.Mode != "" ||
			request.Scope != "branch" ||
			!sampleRunsAllowed(
				report.Nodes,
				request.PreviewNode,
				request.SampleRuns,
			) {
			return &store.RunValidationError{Fields: []dsl.FieldError{
				{
					Path: "/sample_runs", Code: "invalid_sample",
					Message: "Укажите выборки всех источников выбранной ветки.",
				},
			}}
		}
	} else if validation.Valid && request.Sample != nil &&
		!sampleAllowed(report.Nodes, request.Sample.Mode) {
		return &store.RunValidationError{Fields: []dsl.FieldError{
			{
				Path:    "/sample",
				Code:    "invalid_sample",
				Message: "Выберите источник с доступным режимом выборки. Для произвольного запроса запустите выборку вручную.",
			},
		}}
	}

	if validation.Valid {
		principal, _ := auth.PrincipalFrom(ctx)

		_, validation, err = store.ValidateReportReferences(
			ctx,
			q,
			report,
			principal.AccountID,
		)
		if err != nil {
			return err
		}
	}

	if !validation.Valid {
		return runDSLValidationError(validation, indexes)
	}

	row.Dsl = request.DSL
	row.Name = report.Name

	return nil
}

// PreviewBranch уже исключил узлы вне выбранной ветки.
func sampleRunsAllowed(
	nodes []dsl.Node,
	target string,
	runs map[string]uuid.UUID,
) bool {
	count := 0
	for _, node := range nodes {
		def, _ := component.Lookup(node.Component)
		if def.Kind != component.Source {
			continue
		}

		// Ключ выборки не учитывает версии вложенных публикаций.
		if node.Component == dsl.DatasetSource || node.ID == target ||
			runs[node.ID] == uuid.Nil {
			return false
		}

		count++
	}

	return count > 0 && count == len(runs)
}

// sampleAllowed получает проверенную ветку, включая проверку метода Zabbix по маске *.get.
func sampleAllowed(nodes []dsl.Node, mode string) bool {
	if len(nodes) != 1 || nodes[0].Component == dsl.DatasetSource {
		return false
	}

	node := nodes[0]
	if mode != "auto" {
		def, _ := component.Lookup(node.Component)

		return mode == "manual" && def.Kind == component.Source
	}

	switch node.Component {
	case "src.grafana_alerts", "src.zabbix":
		return true
	case "src.jira", "src.prometheus":
		var props struct {
			Query    string `json:"query"`
			CardUUID string `json:"card_uuid"`
		}

		if err := json.Unmarshal(node.Properties, &props); err != nil {
			return false
		}

		if node.Component == "src.jira" {
			return strings.TrimSpace(props.CardUUID) != ""
		}

		return strings.TrimSpace(props.Query) != ""

	default:
		return false
	}
}

func runDSLValidationError(
	validation dsl.ValidationResult,
	indexes []int,
) error {
	for i := range validation.Fields {
		field := &validation.Fields[i]
		if field.Path == "/node_id" && field.Code == "unknown_node" {
			continue
		}

		path, ok := strings.CutPrefix(field.Path, "/nodes/")
		if ok && len(indexes) > 0 {
			token, _, _ := strings.Cut(path, "/")
			n, err := strconv.Atoi(token)

			if err == nil && n >= 0 && n < len(indexes) {
				original := strconv.Itoa(indexes[n])

				field.Path = "/nodes/" + original + path[len(token):]
			}
		}

		field.Path = "/dsl" + field.Path
	}

	return &store.RunValidationError{
		Fields:    validation.Fields,
		Truncated: validation.Truncated,
	}
}
