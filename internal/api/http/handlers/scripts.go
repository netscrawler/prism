package handlers

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	httperrors "support_bot/internal/api/http/errors"
	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/processor/lua"
	"support_bot/internal/service"
	"support_bot/internal/store"

	"github.com/google/uuid"
)

const (
	scriptResource = "script"
)

// ScriptsHandler обслуживает Lua-скрипты и их версии.
type ScriptsHandler struct {
	manager *service.ScriptManager
	maxBody int64
	log     *slog.Logger
}

// NewScriptsHandler создаёт HTTP-обработчик библиотеки Lua.
func NewScriptsHandler(
	manager *service.ScriptManager,
	maxBody int64,
	log *slog.Logger,
) *ScriptsHandler {
	return &ScriptsHandler{manager: manager, maxBody: maxBody, log: log}
}

// AuditDenied записывает отказ в доступе до вызова обработчика.
func (h *ScriptsHandler) AuditDenied(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal, ok := auth.PrincipalFrom(r.Context()); ok {
			perm, action := scriptRouteAccess(r)
			if !auth.HasPerm(principal, perm) {
				err := h.manager.AuditDenied(r.Context(), action)
				h.scriptError(r, uuid.Nil, err).WriteCtx(w, r)

				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func scriptRouteAccess(r *http.Request) (auth.Perm, string) {
	switch {
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		return auth.PermScriptsRead, "script.read"
	case r.Method == http.MethodPut:
		return auth.PermScriptsManage, "script.update"
	case r.Method == http.MethodDelete:
		return auth.PermScriptsManage, "script.delete"
	case strings.HasSuffix(r.Pattern, "/rollback"):
		return auth.PermScriptsManage, "script.rollback"
	default:
		return auth.PermScriptsManage, "script.create"
	}
}

type scriptMetadata struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Revision int64     `json:"revision"`
}

type scriptUsage struct {
	ReportID   uuid.UUID `json:"report_id"`
	ReportName string    `json:"report_name"`
	Archived   bool      `json:"archived"`
}

type scriptListItem struct {
	scriptMetadata

	Usage []scriptUsage `json:"usage"`
}

type scriptWithCode struct {
	scriptMetadata

	Code string `json:"code"`
}

type scriptDetail struct {
	scriptListItem

	Code string `json:"code"`
}

func scriptMetadataFrom(item service.Script) scriptMetadata {
	return scriptMetadata{ID: item.ID, Name: item.Name, Revision: item.Revision}
}

func scriptListItemFrom(item service.Script) scriptListItem {
	usages := make([]scriptUsage, 0, len(item.Usage))
	for _, row := range item.Usage {
		usages = append(usages, scriptUsage{
			ReportID:   row.ReportID,
			ReportName: row.ReportName,
			Archived:   row.Archived,
		})
	}

	return scriptListItem{
		scriptMetadata: scriptMetadataFrom(item),
		Usage:          usages,
	}
}

// List возвращает страницу Lua-скриптов с местами использования.
func (h *ScriptsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, ok := scriptPage(w, r, true)
	if !ok {
		return
	}

	if !utf8.ValidString(page.Q) || strings.ContainsRune(page.Q, 0) {
		invalidReportFilter("q must be valid UTF-8 without NUL").WriteCtx(w, r)

		return
	}

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1–200.
	limit := int32(page.Limit)

	rows, total, err := h.manager.List(
		r.Context(),
		page.Q,
		limit,
		int64(page.Offset),
	)
	if err != nil {
		h.scriptError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	items := make([]scriptListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, scriptListItemFrom(row))
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write scripts",
	)
}

// Get возвращает исходный код Lua-скрипта, места использования и ETag.
func (h *ScriptsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	item, err := h.manager.Get(r.Context(), id)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	w.Header().
		Set("ETag", httplib.ETag(scriptResource, id.String(), item.Revision))
	respondJSON(w, r, h.log, http.StatusOK, scriptDetail{
		scriptListItem: scriptListItemFrom(item), Code: item.Code,
	}, "write script")
}

// Create сохраняет Lua-скрипт и возвращает его публичный URL.
func (h *ScriptsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	item, err := h.manager.Create(r.Context(), input)
	if err != nil {
		h.scriptError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.Header().Set("Location", r.URL.Path+"/"+item.ID.String())
	h.writeScript(w, r, http.StatusCreated, item)
}

// Update сохраняет код Lua-скрипта как новую версию.
func (h *ScriptsHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := scriptMutationTarget(w, r)
	if !ok {
		return
	}

	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	item, err := h.manager.Update(r.Context(), id, revision, input)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	h.writeScript(w, r, http.StatusOK, item)
}

// Delete удаляет Lua-скрипт без зависимостей.
func (h *ScriptsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := scriptMutationTarget(w, r)
	if !ok {
		return
	}

	if err := h.manager.Delete(r.Context(), id, revision); err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *ScriptsHandler) writeScript(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	item service.Script,
) {
	w.Header().
		Set("ETag", httplib.ETag(scriptResource, item.ID.String(), item.Revision))
	respondJSON(w, r, h.log, status, scriptWithCode{
		scriptMetadata: scriptMetadataFrom(item), Code: item.Code,
	}, "write script")
}

func (h *ScriptsHandler) decodeInput(
	w http.ResponseWriter,
	r *http.Request,
) (service.ScriptInput, bool) {
	type payload struct {
		Name    string         `json:"name"`
		Code    *string        `json:"code"`
		Comment jsontext.Value `json:"comment"`
	}

	body, ok := decodeScriptBody[payload](w, r, h.maxBody)
	if !ok {
		return service.ScriptInput{}, false
	}

	if body.Code == nil {
		scriptValidation(
			"code",
			"required",
			"Укажите текст Lua-скрипта.",
		).WriteCtx(w, r)

		return service.ScriptInput{}, false
	}

	comment, ok := decodeReportComment(w, r, body.Comment)
	if !ok {
		return service.ScriptInput{}, false
	}

	return service.ScriptInput{
		Name:    body.Name,
		Code:    *body.Code,
		Comment: comment,
	}, true
}

func decodeScriptBody[T any](
	w http.ResponseWriter,
	r *http.Request,
	limit int64,
) (T, bool) {
	body, failure := httplib.Decode[T](r, limit)
	if failure == nil {
		return body, true
	}

	// Детали ошибки декодера могут содержать фрагменты кода или комментария.
	if failure.Code == http.StatusBadRequest {
		failure = httplib.NewHTTPError(
			failure.Code,
			failure.Kind,
			"Invalid script request body",
		)
	}

	failure.WriteCtx(w, r)

	return body, false
}

func scriptMutationTarget(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, int64, bool) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return uuid.Nil, 0, false
	}

	revision, failure := httplib.ParseIfMatch(r, scriptResource, id.String())
	if failure != nil {
		failure.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

func scriptPage(
	w http.ResponseWriter,
	r *http.Request,
	acceptsSearch bool,
) (httplib.Page, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		invalidReportFilter("invalid query encoding").WriteCtx(w, r)

		return httplib.Page{}, false
	}

	if !acceptsSearch && query.Has("q") {
		invalidReportFilter(
			"q is not supported for script versions",
		).WriteCtx(w, r)

		return httplib.Page{}, false
	}

	page, failure := httplib.ParsePage(r)
	if failure != nil {
		failure.WriteCtx(w, r)

		return httplib.Page{}, false
	}

	return page, true
}

func scriptValidation(field, code, message string) *httplib.HTTPError {
	return httplib.ValidationFailed(
		"Lua-скрипт не прошёл проверку.",
		httplib.FieldError{
			Path: new("/" + field), Code: code, Message: message,
		},
	)
}

func (h *ScriptsHandler) scriptError(
	r *http.Request,
	id uuid.UUID,
	err error,
) *httplib.HTTPError {
	if compilation, ok := errors.AsType[*lua.CompileError](err); ok {
		return scriptValidation(
			"code",
			"lua_compile",
			fmt.Sprintf("Строка %d: %s", compilation.Line, compilation.Message),
		)
	}

	if invalid, ok := errors.AsType[*auth.ValidationError](err); ok {
		return scriptValidation(invalid.Field, invalid.Code, invalid.Message)
	}

	if conflict, ok := errors.AsType[*store.VersionConflictError](err); ok {
		return httplib.VersionConflict(
			scriptResource,
			id.String(),
			conflict.Current,
		)
	}

	if used, ok := errors.AsType[*service.ScriptInUseError](err); ok {
		failure := httplib.NewHTTPError(
			http.StatusConflict,
			"resource_in_use",
			"Script is in use",
		)
		for _, report := range used.Reports {
			failure.Dependencies = append(
				failure.Dependencies,
				httplib.Dependency{
					Type: reportObjectType, ID: report.ReportID,
				},
			)
		}

		appendRunDependencies(failure, used.RunIDs)

		return failure
	}

	if errors.Is(err, models.ErrAlreadyExist) {
		return httplib.NewHTTPError(
			http.StatusConflict,
			"script_name_conflict",
			"Script name is already in use",
		)
	}

	if failure, ok := httperrors.FromDomain(err); ok {
		return failure
	}

	h.log.ErrorContext(r.Context(), "script operation failed")

	return httplib.ErrInternal
}
