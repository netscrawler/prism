package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"prism/internal/alert"
	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// AlertRulesHandler обслуживает просмотр и изменение правил алертов.
type AlertRulesHandler struct {
	store   *alert.RuleStore
	maxBody int64
	log     *slog.Logger
}

func NewAlertRulesHandler(
	rules *alert.RuleStore,
	maxBody int64,
	log *slog.Logger,
) *AlertRulesHandler {
	return &AlertRulesHandler{store: rules, maxBody: maxBody, log: log}
}

func (h *AlertRulesHandler) List(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		invalidReportFilter("invalid query encoding").WriteCtx(w, r)

		return
	}

	page, herr := httplib.ParsePage(r, "enabled")
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if !utf8.ValidString(page.Q) || strings.ContainsRune(page.Q, 0) {
		invalidReportFilter("invalid search text").WriteCtx(w, r)

		return
	}

	enabled, herr := reportBoolFilter(query, "enabled")
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	items, total, err := h.store.List(
		r.Context(),
		page.Q,
		enabled,
		int64(page.Limit),
		int64(page.Offset),
	)
	if err != nil {
		h.ruleError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write alert rules",
	)
}

func (h *AlertRulesHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	rule, err := h.store.Get(r.Context(), id)
	if err != nil {
		h.ruleError(r, id, err).WriteCtx(w, r)

		return
	}

	h.respondRule(w, r, http.StatusOK, rule)
}

func (h *AlertRulesHandler) Create(w http.ResponseWriter, r *http.Request) {
	in, herr := httplib.Decode[alert.RuleInput](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	rule, err := h.store.Create(r.Context(), in)
	if err != nil {
		h.ruleError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.Header().Set(httplib.Location, r.URL.Path+"/"+rule.ID.String())
	h.respondRule(w, r, http.StatusCreated, rule)
}

func (h *AlertRulesHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	current, err := h.store.Get(r.Context(), id)
	if err == nil && !current.Actions.Edit {
		err = auth.ErrPermissionDenied
	}

	if err != nil {
		h.ruleError(r, id, err).WriteCtx(w, r)

		return
	}

	rev, herr := httplib.ParseIfMatch(r, alert.RuleObjectType, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	in, herr := httplib.Decode[alert.RuleInput](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	rule, err := h.store.Update(r.Context(), id, rev, in)
	if err != nil {
		h.ruleError(r, id, err).WriteCtx(w, r)

		return
	}

	h.respondRule(w, r, http.StatusOK, rule)
}

func (h *AlertRulesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		h.ruleError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *AlertRulesHandler) respondRule(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	rule alert.Rule,
) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(alert.RuleObjectType, rule.ID.String(), rule.Revision))
	respondJSON(w, r, h.log, status, rule, "write alert rule")
}

func (h *AlertRulesHandler) ruleError(
	r *http.Request,
	id uuid.UUID,
	err error,
) *httplib.HTTPError {
	if response, ok := httperrors.FromDomain(err); ok {
		return response
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		return httplib.VersionConflict(
			alert.RuleObjectType,
			id.String(),
			conflict.Current,
		)
	}

	if invalid, ok := errors.AsType[*alert.RuleValidationError](err); ok {
		return httplib.ValidationError([]httplib.FieldError{{
			Path: &invalid.Path, Code: invalid.Code, Message: invalid.Message,
		}})
	}

	if errors.Is(err, alert.ErrRuleNameConflict) {
		return httplib.NewHTTPError(
			http.StatusConflict,
			"entity_key_conflict",
			"Alert rule name is already in use",
		)
	}

	h.log.ErrorContext(r.Context(), "alert rule operation failed")

	return httplib.ErrInternal
}
