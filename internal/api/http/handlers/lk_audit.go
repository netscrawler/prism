package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// AuditHandler обслуживает чтение журнала аудита.
type AuditHandler struct {
	// queries читает страницу событий вместе с числом совпадений.
	queries *sqlcgen.Queries
	// log регистрирует сбои чтения и записи ответа.
	log *slog.Logger
	// retention задаёт срок хранения, совпадающий с порогом фоновой очистки.
	retention time.Duration
}

// NewAuditHandler создаёт обработчик журнала аудита.
func NewAuditHandler(
	queries *sqlcgen.Queries,
	retention time.Duration,
	log *slog.Logger,
) *AuditHandler {
	return &AuditHandler{queries: queries, retention: retention, log: log}
}

// List возвращает страницу аудита с фильтрами и числом найденных записей.
func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request) {
	filter, herr := parseAuditFilters(r)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	filter.RetentionCutoff = pgtype.Timestamptz{
		Time:  audit.RetentionCutoff(time.Now(), h.retention),
		Valid: true,
	}

	row, err := h.queries.ListAuditEvents(r.Context(), filter)
	if err != nil {
		h.log.ErrorContext(r.Context(), "read audit journal")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	body := struct {
		Items json.RawMessage `json:"items"`
		Total int64           `json:"total"`
	}{Items: row.Items, Total: row.Total}

	if err := httplib.RespondJSON(w, http.StatusOK, body); err != nil {
		h.log.WarnContext(r.Context(), "write audit journal")
	}
}

func parseAuditFilters(
	r *http.Request,
) (sqlcgen.ListAuditEventsParams, *httplib.HTTPError) {
	const (
		actorIDParam = "actor_id"
		fromParam    = "from"
		toParam      = "to"
	)

	var filter sqlcgen.ListAuditEventsParams

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return filter, invalidAuditFilter("Invalid query string")
	}

	if query.Has("q") {
		return filter, httplib.NewHTTPError(
			http.StatusBadRequest,
			"unknown_filter",
			"Unknown query parameter q",
		)
	}

	names := []string{
		actorIDParam,
		"action",
		"object_type",
		"object_id",
		fromParam,
		toParam,
	}

	page, herr := httplib.ParsePage(r, names...)
	if herr != nil {
		return filter, herr
	}

	for _, name := range names {
		if values, exists := query[name]; exists &&
			(len(values) != 1 || values[0] == "") {
			return filter, invalidAuditFilter(
				"Expected one non-empty value for " + name,
			)
		}
	}

	if raw := query.Get(actorIDParam); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return filter, invalidAuditFilter("Expected UUID for actor_id")
		}

		filter.ActorID = pgtype.UUID{Bytes: id, Valid: true}
	}

	for name, target := range map[string]**string{
		"action": &filter.Action, "object_type": &filter.ObjectType, "object_id": &filter.ObjectKey,
	} {
		if raw := query.Get(name); raw != "" {
			if strings.ContainsRune(raw, 0) || !utf8.ValidString(raw) {
				return filter, invalidAuditFilter("Invalid text for " + name)
			}

			*target = &raw
		}
	}

	for name, target := range map[string]*pgtype.Timestamptz{
		fromParam: &filter.CreatedFrom,
		toParam:   &filter.CreatedTo,
	} {
		if raw := query.Get(name); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return filter, invalidAuditFilter(
					"Expected RFC 3339 timestamp for " + name,
				)
			}

			*target = pgtype.Timestamptz{Time: parsed, Valid: true}
		}
	}

	if filter.CreatedFrom.Valid && filter.CreatedTo.Valid &&
		!filter.CreatedFrom.Time.Before(filter.CreatedTo.Time) {
		return filter, invalidAuditFilter("from must be earlier than to")
	}

	filter.CreatedFrom.Time = ceilJournalTime(filter.CreatedFrom.Time)
	filter.CreatedTo.Time = ceilJournalTime(filter.CreatedTo.Time)
	filter.PageSize, filter.PageOffset = int64(page.Limit), int64(page.Offset)

	return filter, nil
}

func invalidAuditFilter(message string) *httplib.HTTPError {
	return httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", message)
}
