package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/evaluator"
	"prism/internal/models"
	"prism/internal/pkg/secret"
	"prism/internal/processor/lua"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	reportLuaComponent  = "xf.lua"
	reportHTTPComponent = "src.http"
)

var reportEvaluationEngine = sync.OnceValues(evaluator.NewEngine)

type reportLuaProperties struct {
	Script     string `json:"script"`
	ScriptName string `json:"script_name"`
}

// ValidateReportDSL проверяет DSL и компилирует выражения и встроенные скрипты.
func ValidateReportDSL(raw []byte) (dsl.Report, dsl.ValidationResult, error) {
	return validateExpressions(dsl.Validate(raw, dsl.ValidationContext{}))
}

// ValidateBranchDSL проверяет уже выделенную ветку и компилирует её скрипты.
func ValidateBranchDSL(raw []byte) (dsl.Report, dsl.ValidationResult, error) {
	return validateExpressions(dsl.ValidateBranch(raw))
}

func validateExpressions(
	report dsl.Report,
	result dsl.ValidationResult,
) (dsl.Report, dsl.ValidationResult, error) {
	if !result.Valid {
		return report, result, nil
	}

	engine, err := reportEvaluationEngine()
	if err != nil {
		return report, result, err
	}

	var fields []dsl.FieldError

	if err := engine.CompileEvaluation(report.Evaluation); err != nil {
		fields = append(fields, dsl.FieldError{
			Path: "/evaluation", Code: "cel_compile",
			Message: "Недопустимое условие отправки CEL.",
		})
	}

	for i, node := range report.Nodes {
		if node.Component != reportLuaComponent {
			continue
		}

		var properties reportLuaProperties

		if err := json.Unmarshal(node.Properties, &properties); err != nil {
			return report, result, err
		}

		if properties.Script != "" {
			if err := lua.Compile(properties.Script); err != nil {
				fields = append(
					fields,
					reportLuaError(reportNodePath(i)+"/properties/script", err),
				)
			}
		}
	}

	return report, dsl.NewValidationResult(fields), nil
}

func reportLuaError(path string, inlineErr error) dsl.FieldError {
	message := "Недопустимый скрипт Lua."

	issue, ok := errors.AsType[*lua.CompileError](inlineErr)
	if ok && issue.Line > 0 {
		reason := "Ошибка компиляции Lua"
		if strings.TrimPrefix(issue.Message, "at EOF: ") == "syntax error" {
			reason = "Ошибка синтаксиса Lua"
		}

		message = fmt.Sprintf(
			"%s, строка %d. Проверьте код.",
			reason,
			issue.Line,
		)
	}

	return dsl.FieldError{Path: path, Code: "lua_compile", Message: message}
}

// ReportReferences содержит ID связей отчёта, проверенных в текущей транзакции.
type ReportReferences struct {
	Datasets         []dataset.Source
	LocalConnections []string
	RecipientIDs     []int32
	CronIDs          []int32
}

// ValidateReportReferences проверяет ссылки ранее проверенного DSL и блокирует строки.
// Вызывающий держит транзакцию открытой до записи отчёта и его связей.
func ValidateReportReferences(
	ctx context.Context,
	q *sqlcgen.Queries,
	report dsl.Report,
	actorID uuid.UUID,
) (ReportReferences, dsl.ValidationResult, error) {
	var sources []dataset.Source

	for i, node := range report.Nodes {
		if node.Component != dsl.DatasetSource {
			continue
		}

		// Проверка и запись ссылок должны видеть одну и ту же публикацию.
		if len(sources) == 0 {
			if err := q.LockDatasetPublications(ctx); err != nil {
				return ReportReferences{}, dsl.ValidationResult{}, err
			}
		}

		nodes := report.Nodes[i : i+1]
		err := CheckReportDatasets(ctx, q, actorID, nodes, report.Parameters)

		if errors.Is(err, models.ErrNotFound) {
			issue := dsl.FieldError{
				Path:    reportNodePath(i) + "/properties",
				Code:    "invalid_dataset_reference",
				Message: "Набор данных недоступен или ссылка задана неверно.",
			}

			return ReportReferences{}, dsl.NewValidationResult(
				[]dsl.FieldError{issue},
			), nil
		}

		if err != nil {
			return ReportReferences{}, dsl.ValidationResult{}, err
		}

		selected, err := dataset.Sources(dsl.Dataset{Nodes: nodes})
		if err != nil {
			return ReportReferences{}, dsl.ValidationResult{}, err
		}

		sources = append(sources, selected...)
	}

	refs, result, err := validateGraphReferences(ctx, q, report, actorID)

	refs.Datasets = sources

	return refs, result, err
}

func validateGraphReferences(
	ctx context.Context,
	q *sqlcgen.Queries,
	report dsl.Report,
	actorID uuid.UUID,
) (ReportReferences, dsl.ValidationResult, error) {
	refs := ReportReferences{
		RecipientIDs: make([]int32, len(report.Recipients)),
		CronIDs:      make([]int32, len(report.Crons)),
	}

	fields, err := checkDashboardTargets(ctx, q, report)
	if err != nil {
		return ReportReferences{}, dsl.ValidationResult{}, err
	}

	for i, name := range report.Recipients {
		id, err := checkReportRecipient(
			ctx,
			q,
			name,
			"/recipients/"+strconv.Itoa(i), actorID,
		)
		if queryErr := appendReportField(&fields, err); queryErr != nil {
			return ReportReferences{}, dsl.ValidationResult{}, queryErr
		}

		refs.RecipientIDs[i] = id
	}

	for i, name := range report.Crons {
		id, err := checkReportCron(
			ctx,
			q,
			name,
			"/crons/"+strconv.Itoa(i),
			actorID,
		)
		if queryErr := appendReportField(&fields, err); queryErr != nil {
			return ReportReferences{}, dsl.ValidationResult{}, queryErr
		}

		refs.CronIDs[i] = id
	}

	for i, node := range report.Nodes {
		if connection.IsLocal(node.Connection) {
			refs.LocalConnections = append(
				refs.LocalConnections,
				node.Connection,
			)
		}

		path := reportNodePath(i)
		err := checkReportConnection(ctx, q, node, path+"/connection", actorID)

		if queryErr := appendReportField(&fields, err); queryErr != nil {
			return ReportReferences{}, dsl.ValidationResult{}, queryErr
		}

		// Проверяем доступ к секрету, не раскрывая совместимость со скрытым хостом.
		if err != nil {
			node.Connection = ""
		}

		err = checkReportNodeReference(
			ctx,
			q,
			node,
			path+"/properties",
			actorID,
		)
		if queryErr := appendReportField(&fields, err); queryErr != nil {
			return ReportReferences{}, dsl.ValidationResult{}, queryErr
		}
	}

	if len(fields) != 0 {
		return ReportReferences{}, dsl.NewValidationResult(fields), nil
	}

	return refs, dsl.NewValidationResult(nil), nil
}

func appendReportField(fields *[]dsl.FieldError, err error) error {
	if issue, ok := errors.AsType[dsl.FieldError](err); ok {
		*fields = append(*fields, issue)

		return nil
	}

	return err
}

func reportNodePath(index int) string {
	return "/nodes/" + strconv.Itoa(index)
}

func checkReportRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	name, path string, actorID uuid.UUID,
) (int32, error) {
	row, err := q.LockReportRecipient(ctx, name)
	if err == nil {
		err = checkDeliveryUse(ctx, q, row.PublicID, actorID)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return 0, dsl.FieldError{
			Path:    path,
			Code:    "recipient_not_found",
			Message: "Получатель не найден.",
		}
	}

	if err != nil {
		return 0, fmt.Errorf("lock report recipient: %w", err)
	}

	return row.ID, checkReportRecipientChannel(ctx, q, row, path)
}

func checkReportRecipientChannel(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient sqlcgen.LockReportRecipientRow,
	path string,
) error {
	switch models.RecipientType(derefStr(recipient.Type)) {
	case models.TelegramRecipient, models.MaxRecipient:
		if recipient.ChatID != nil {
			channel, err := q.LockReportChatChannel(ctx, *recipient.ChatID)
			if err == nil && channel == *recipient.Type {
				return nil
			}

			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock report recipient chat: %w", err)
			}
		}

		return dsl.FieldError{
			Path:    path,
			Code:    "recipient_chat_mismatch",
			Message: "Чат должен существовать и соответствовать каналу получателя.",
		}

	case models.EmailRecipient:
		if recipient.EmailID != nil {
			destinations, err := q.LockReportEmailTemplate(
				ctx,
				*recipient.EmailID,
			)
			if err == nil && len(destinations) != 0 {
				return nil
			}

			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf(
					"lock report recipient email template: %w",
					err,
				)
			}
		}

	case models.SambaRecipient:
		if derefStr(recipient.RemotePath) != "" {
			return nil
		}
	}

	return dsl.FieldError{
		Path:    path,
		Code:    "invalid_recipient",
		Message: "У получателя неподдерживаемый тип или отсутствуют настройки доставки.",
	}
}

func checkReportCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	name, path string, actorID uuid.UUID,
) (int32, error) {
	row, err := q.LockReportCron(ctx, name)
	if err == nil {
		err = checkDeliveryUse(ctx, q, row.PublicID, actorID)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return 0, dsl.FieldError{
			Path:    path,
			Code:    "cron_not_found",
			Message: "Расписание не найдено.",
		}
	}

	if err != nil {
		return 0, fmt.Errorf("lock report cron: %w", err)
	}

	if _, err := models.NewCron(row.Cron); err != nil {
		return 0, dsl.FieldError{
			Path:    path,
			Code:    "invalid_cron",
			Message: "У расписания недопустимое выражение cron.",
		}
	}

	return row.ID, nil
}

func checkReportConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	node dsl.Node,
	path string,
	actorID uuid.UUID,
) error {
	err := lockNodeConnection(ctx, q, node, actorID)

	switch {
	case errors.Is(err, connection.ErrKindMismatch):
		return dsl.FieldError{
			Path:    path,
			Code:    "connection_kind_mismatch",
			Message: "Вид подключения не подходит компоненту.",
		}

	case errors.Is(err, connection.ErrNotFound):
		return dsl.FieldError{
			Path:    path,
			Code:    "connection_not_found",
			Message: "Подключение не найдено.",
		}

	default:
		return err
	}
}

func checkReportNodeReference(
	ctx context.Context,
	q *sqlcgen.Queries,
	node dsl.Node,
	path string,
	actorID uuid.UUID,
) error {
	switch node.Component {
	case reportLuaComponent:
		var properties reportLuaProperties

		if err := json.Unmarshal(node.Properties, &properties); err != nil {
			return err
		}

		if properties.ScriptName != "" {
			return checkReportLibraryScript(
				ctx,
				q,
				properties.ScriptName,
				path+"/script_name",
				actorID,
			)
		}

	case reportHTTPComponent:
		var properties struct {
			Secret   string `json:"secret"`
			CardUUID string `json:"card_uuid"`
		}

		if err := json.Unmarshal(node.Properties, &properties); err != nil {
			return err
		}

		if properties.Secret != "" {
			return checkReportSecret(
				ctx,
				q,
				properties.Secret,
				path+"/secret",
				actorID,
				node.Connection,
				properties.CardUUID,
			)
		}
	}

	return nil
}

func checkReportLibraryScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	name, path string,
	actorID uuid.UUID,
) error {
	if strings.ContainsRune(name, 0) {
		return dsl.FieldError{
			Path:    path,
			Code:    "invalid_reference",
			Message: "Имя скрипта содержит нулевой символ.",
		}
	}

	var script string

	id, err := q.LockReportScript(ctx, name)
	if err == nil {
		script, err = q.GetReportScriptForUse(
			ctx,
			sqlcgen.GetReportScriptForUseParams{
				ID:    id,
				Actor: pgtype.UUID{Bytes: actorID, Valid: actorID != uuid.Nil},
			},
		)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return dsl.FieldError{
			Path:    path,
			Code:    "script_not_found",
			Message: "Скрипт Lua не найден.",
		}
	}

	if err != nil {
		return fmt.Errorf("lock report script: %w", err)
	}

	if err := lua.Compile(script); err != nil {
		return reportLuaError(path, nil)
	}

	return nil
}

func checkReportSecret(
	ctx context.Context,
	q *sqlcgen.Queries,
	name, path string,
	actorID uuid.UUID,
	connectionName, address string,
) error {
	if strings.ContainsRune(name, 0) {
		return dsl.FieldError{
			Path:    path,
			Code:    "invalid_reference",
			Message: "Имя секрета содержит нулевой символ.",
		}
	}

	row, err := q.LockReportSecret(
		ctx,
		sqlcgen.LockReportSecretParams{
			Name:           name,
			ConnectionName: connectionName,
			Actor: pgtype.UUID{
				Bytes: actorID,
				Valid: actorID != uuid.Nil,
			},
		},
	)
	if err == nil {
		err = checkSourceUse(ctx, q, row.ID, actorID)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return dsl.FieldError{
			Path: path, Code: "secret_not_found", Message: "Секрет не найден.",
		}
	}

	if err != nil {
		return err
	}

	if connectionName != "" {
		address = row.BaseUrl
	}

	if address == "" && connectionName == "" {
		return nil
	}

	u, err := connection.ParseHTTPURL(address)
	if err != nil || u.User != nil || !secret.HostMatches(row.Host, u) {
		return dsl.FieldError{
			Path:    path,
			Code:    "secret_host_conflict",
			Message: "Секрет не подходит для адреса источника.",
		}
	}

	return nil
}

func checkDeliveryUse(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	actor uuid.UUID,
) error {
	allowed, err := q.CheckDeliveryUse(
		ctx,
		sqlcgen.CheckDeliveryUseParams{
			ID:    id,
			Actor: pgtype.UUID{Bytes: actor, Valid: actor != uuid.Nil},
		},
	)
	if err == nil && !allowed {
		return pgx.ErrNoRows
	}

	return err
}
