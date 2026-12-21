package handlers

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"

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

	filter.RetentionCutoff = h.cutoff()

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

func (h *AuditHandler) cutoff() pgtype.Timestamptz {
	return pgtype.Timestamptz{
		Time:  audit.RetentionCutoff(time.Now(), h.retention),
		Valid: true,
	}
}

// FilterOptions возвращает варианты фильтров за весь срок хранения журнала.
func (h *AuditHandler) FilterOptions(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		httplib.NewHTTPError(http.StatusBadRequest, "unknown_filter", "This route does not accept query parameters").
			WriteCtx(w, r)

		return
	}

	options, err := h.queries.AuditFilterOptions(r.Context(), h.cutoff())
	if err != nil {
		h.log.ErrorContext(r.Context(), "read audit filters")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		json.RawMessage(options),
		"write audit filters",
	)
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

	page, herr := httplib.ParsePage(
		r,
		actorIDParam,
		"actor_ref",
		"action",
		"object_type",
		"object_ref",
		"object_id",
		fromParam,
		toParam,
	)
	if herr != nil {
		return filter, herr
	}

	for _, name := range []string{"object_id", fromParam, toParam} {
		if len(query[name]) > 1 {
			return filter, invalidAuditFilter("Expected one value for " + name)
		}
	}

	for _, raw := range query[actorIDParam] {
		id, err := uuid.Parse(raw)
		if err != nil {
			return filter, invalidAuditFilter("Expected UUID for actor_id")
		}

		filter.ActorIds = append(
			filter.ActorIds,
			pgtype.UUID{Bytes: id, Valid: true},
		)
	}

	for _, name := range []string{"action", "object_type", "object_id", fromParam, toParam} {
		for _, raw := range query[name] {
			if raw == "" || strings.ContainsRune(raw, 0) ||
				!utf8.ValidString(raw) {
				return filter, invalidAuditFilter("Invalid text for " + name)
			}
		}
	}

	filter.Actions = query["action"]
	filter.ObjectTypes = query["object_type"]

	if raw := query.Get("object_id"); raw != "" {
		filter.ObjectKey = &raw
	}

	for name, target := range map[string]*[][]byte{
		"actor_ref":  &filter.ActorRefs,
		"object_ref": &filter.ObjectRefs,
	} {
		for _, raw := range query[name] {
			var pair [2]*string

			data := []byte(raw)
			if jsonv2.Unmarshal(data, &pair) != nil || pair[0] == nil ||
				pair[1] == nil ||
				*pair[0] == "" ||
				strings.ContainsRune(*pair[0], 0) ||
				strings.ContainsRune(*pair[1], 0) {
				return filter, invalidAuditFilter(
					"Expected a pair of strings for " + name,
				)
			}

			*target = append(*target, data)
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
