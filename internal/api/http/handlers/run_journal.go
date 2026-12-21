package handlers

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	runFailedCode = "run_failed"
)

type runViewer struct {
	ID          uuid.UUID              `json:"id"`
	ReportID    *uuid.UUID             `json:"report_id"`
	ReportTitle *string                `json:"report_title"`
	Mode        string                 `json:"mode"`
	State       models.RunStatus       `json:"state"`
	CreatedAt   time.Time              `json:"created_at"`
	StartedAt   *time.Time             `json:"started_at"`
	FinishedAt  *time.Time             `json:"finished_at"`
	Period      *models.ResolvedPeriod `json:"period"`
	Artifacts   []runArtifact          `json:"artifacts"`
	Error       *runJournalError       `json:"error"`
	SkipReason  *string                `json:"skip_reason"`
}

type runFull struct {
	runViewer

	Kind                string                     `json:"type"`
	ActorID             *uuid.UUID                 `json:"actor_id"`
	ReportRevision      *int64                     `json:"report_revision"`
	ReportVersion       *int32                     `json:"report_version"`
	ScheduledAt         *time.Time                 `json:"scheduled_at"`
	DeadlineAt          *time.Time                 `json:"deadline_at"`
	CleanupObligationID *uuid.UUID                 `json:"cleanup_obligation_id,omitempty"`
	Nodes               []models.RunNodeTelemetry  `json:"nodes"`
	Deliveries          []store.RunJournalDelivery `json:"deliveries,omitzero"`
}

type runArtifact struct {
	store.RunJournalArtifact

	DownloadURL string `json:"download_url"`
}

type runJournalError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

// List returns a page of runs visible to the authenticated account.
func (h *RunsHandler) List(w http.ResponseWriter, r *http.Request) {
	filter, herr := parseRunJournalFilters(r)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	h.readJournal(w, r, filter)
}

// FilterOptions возвращает имена отчётов и авторов из доступной части журнала.
func (h *RunsHandler) FilterOptions(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		httplib.NewHTTPError(http.StatusBadRequest, "unknown_filter", "This route does not accept query parameters").
			WriteCtx(w, r)

		return
	}

	p, ok := principal(w, r)
	if !ok {
		return
	}

	options, err := h.store.JournalOptions(
		r.Context(),
		p.AccountID,
		auth.IsEditorOrAdmin(p),
	)
	if err != nil {
		h.log.ErrorContext(r.Context(), "read run journal filters failed")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		options,
		"write run journal filters",
	)
}

// Get returns the role-specific projection for a single visible run.
func (h *RunsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	if r.URL.RawQuery != "" {
		httplib.NewHTTPError(http.StatusBadRequest, "unknown_filter", "This route does not accept query parameters").
			WriteCtx(w, r)

		return
	}

	h.readJournal(w, r, sqlcgen.ListRunJournalParams{
		RunID:    pgtype.UUID{Bytes: id, Valid: true},
		PageSize: 1,
	})
}

func (h *RunsHandler) readJournal(
	w http.ResponseWriter,
	r *http.Request,
	filter sqlcgen.ListRunJournalParams,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	ctx := r.Context()

	filter.AccountID = pgtype.UUID{Bytes: p.AccountID, Valid: true}
	filter.Privileged = auth.IsEditorOrAdmin(p)

	entries, total, err := h.store.Journal(ctx, filter)
	if err != nil {
		h.log.ErrorContext(ctx, "read run journal failed")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	requestID := httplib.RequestIDFrom(ctx)
	if filter.RunID.Valid {
		if len(entries) == 0 {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		respondJSON(
			w,
			r,
			h.log,
			http.StatusOK,
			projectRun(
				entries[0],
				filter.Privileged,
				requestID,
			),
			"write run status",
		)

		return
	}

	items := make([]any, 0, len(entries))
	for _, entry := range entries {
		items = append(items, projectRun(entry, filter.Privileged, requestID))
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write run journal",
	)
}

func parseRunJournalFilters(
	r *http.Request,
) (sqlcgen.ListRunJournalParams, *httplib.HTTPError) {
	var filter sqlcgen.ListRunJournalParams

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return filter, invalidRunJournalFilter("Invalid query string")
	}

	if _, hasSearch := query["q"]; hasSearch {
		return filter, httplib.NewHTTPError(
			http.StatusBadRequest,
			"unknown_filter",
			"Unknown query parameter q",
		)
	}

	names := []string{"type", "state", "from", "to"}

	page, herr := httplib.ParsePage(
		r,
		append(names, "report_id", "actor_id")...)
	if herr != nil {
		return filter, herr
	}

	for _, name := range names {
		if values, exists := query[name]; exists &&
			(len(values) != 1 || values[0] == "") {
			return filter, invalidRunJournalFilter(
				"Expected one non-empty value for " + name,
			)
		}
	}

	for name, target := range map[string]*[]pgtype.UUID{
		"report_id": &filter.ReportIds,
		"actor_id":  &filter.ActorIds,
	} {
		for _, raw := range query[name] {
			id, err := uuid.Parse(raw)
			if err != nil {
				return filter, invalidRunJournalFilter(
					"Expected UUID for " + name,
				)
			}

			*target = append(*target, pgtype.UUID{Bytes: id, Valid: true})
		}
	}

	for name, target := range map[string]*pgtype.Timestamptz{"from": &filter.CreatedFrom, "to": &filter.CreatedTo} {
		if raw := query.Get(name); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return filter, invalidRunJournalFilter(
					"Expected RFC 3339 timestamp for " + name,
				)
			}

			*target = pgtype.Timestamptz{Time: parsed, Valid: true}
		}
	}

	if filter.CreatedFrom.Valid && filter.CreatedTo.Valid &&
		!filter.CreatedFrom.Time.Before(filter.CreatedTo.Time) {
		return filter, invalidRunJournalFilter("from must be earlier than to")
	}

	filter.CreatedFrom.Time = ceilJournalTime(filter.CreatedFrom.Time)
	filter.CreatedTo.Time = ceilJournalTime(filter.CreatedTo.Time)

	if kind := query.Get("type"); kind != "" {
		if !slices.Contains(
			[]string{
				"cron",
				"manual",
				"test",
				"web",
				"telegram",
				"public",
				"cleanup",
				"preview",
				"view",
			},
			kind,
		) {
			return filter, invalidRunJournalFilter("Unknown run type")
		}

		filter.Kind = &kind
	}

	if state := query.Get("state"); state != "" {
		if !slices.Contains(
			[]string{
				"queued",
				"running",
				"succeeded",
				"skipped",
				"partial",
				"failed",
				"interrupted",
				"cancelled",
			},
			state,
		) {
			return filter, invalidRunJournalFilter("Unknown run state")
		}

		filter.State = &state
	}

	filter.PageSize, filter.PageOffset = int64(page.Limit), int64(page.Offset)

	return filter, nil
}

func invalidRunJournalFilter(message string) *httplib.HTTPError {
	return httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", message)
}

// PostgreSQL stores microseconds. Ceiling preserves both >= from and < to.
func ceilJournalTime(value time.Time) time.Time {
	floor := value.Truncate(time.Microsecond)
	if floor.Equal(value) {
		return value
	}

	return floor.Add(time.Microsecond)
}

func projectRun(
	entry store.RunJournalEntry,
	privileged bool,
	requestID string,
) any {
	view := runViewer{
		ID:          entry.ID,
		ReportID:    entry.ReportID,
		ReportTitle: entry.ReportTitle,
		Mode:        entry.Mode,
		State:       entry.State,
		CreatedAt:   entry.CreatedAt.UTC(),
		StartedAt: utcRunTime(
			entry.StartedAt,
		),
		FinishedAt: utcRunTime(entry.FinishedAt),
		Period:     entry.Period,
		Artifacts:  make([]runArtifact, 0, len(entry.Artifacts)),
	}

	for _, file := range entry.Artifacts {
		file.ExpiresAt = file.ExpiresAt.UTC()
		view.Artifacts = append(view.Artifacts, runArtifact{
			RunJournalArtifact: file,
			DownloadURL: runStatusURL(
				entry.ID,
			) + "/artifacts/" + file.ID.String(),
		})
	}

	if entry.Period != nil {
		period := *entry.Period

		period.From, period.To = period.From.UTC(), period.To.UTC()
		view.Period = &period
	}

	if entry.ErrorCode != nil || entry.State.IsFailure() {
		code := runFailedCode
		if entry.ErrorCode != nil {
			code = *entry.ErrorCode
		}

		code, message := safeRunJournalError(code)

		view.Error = &runJournalError{
			Code:      code,
			Message:   message,
			RequestID: requestID,
		}
	}

	if entry.SkipReason != nil && slices.Contains(
		[]string{
			"busy",
			"queue_full",
			"duplicate",
			"evaluate",
			"no_artifacts",
			"no_recipients",
			"nothing_to_deliver",
		},
		*entry.SkipReason,
	) {
		view.SkipReason = entry.SkipReason
	}

	if !privileged {
		return view
	}

	nodes := make([]models.RunNodeTelemetry, 0, len(entry.Nodes))
	for _, node := range entry.Nodes {
		node.StartedAt = utcRunTime(node.StartedAt)
		node.Message = ""

		if node.Code != "" {
			node.Code, node.Message = safeRunJournalError(node.Code)
		}

		nodes = append(nodes, node)
	}

	for i := range entry.Deliveries {
		delivery := &entry.Deliveries[i]

		delivery.CreatedAt = delivery.CreatedAt.UTC()
		delivery.UpdatedAt = delivery.UpdatedAt.UTC()
	}

	return runFull{
		runViewer:      view,
		Kind:           entry.Kind,
		ActorID:        entry.ActorID,
		ReportRevision: entry.ReportRevision,
		ReportVersion:  entry.ReportVersion,
		ScheduledAt: utcRunTime(
			entry.ScheduledAt,
		),
		DeadlineAt:          utcRunTime(entry.DeadlineAt),
		CleanupObligationID: entry.CleanupObligationID,
		Nodes:               nodes,
		Deliveries:          entry.Deliveries,
	}
}

func utcRunTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}

	return new(t.UTC())
}

// Only known codes and fixed messages cross the API boundary.
func safeRunJournalError(code string) (string, string) {
	switch code {
	case "sql_failed":
		return code, "SQL transformation failed"
	case "postgres_syntax_error":
		return code, "PostgreSQL syntax error"
	case "source_failed":
		return code, "Failed to fetch source data"
	case "lua_failed", "lua_outputs_mismatch":
		return code, "Lua transformation failed"
	case "assertion_failed":
		return code, "Report assertion failed"
	case "evaluation_failed":
		return code, "Report evaluation failed"
	case "dependency_changed":
		return code, "A run dependency changed before execution"
	case "run_timeout", "queue_timeout", "timeout":
		return code, "The operation exceeded its time limit"
	case "process_restarted", "process_interrupted":
		return code, "The run was interrupted"
	case "account_disabled",
		"telegram_unlinked",
		"report_archived",
		"report_unavailable",
		"cancelled":
		return code, "The operation was cancelled"
	case "authorization_failed":
		return code, "Failed to verify run access"
	case "no_artifacts", "render_failed":
		return code, "Report output failed"
	case "delivery_failed":
		return code, "Report delivery failed"
	case "delivery_unknown":
		return code, "Report delivery could not be confirmed"
	case "cleanup_failed":
		return code, "Message could not be deleted"
	case "result_too_large":
		return code, "Run output exceeded its size limit"
	case "storage_full":
		return code, "Artifact storage is full"
	case "workspace_limit_exceeded":
		return code, "Run workspace exceeded its size limit"
	case "invalid_snapshot",
		"report_load_failed",
		"invalid_run_result",
		"dedup_failed",
		"reserved_table_name",
		"table_name_conflict":
		return code, "Report execution failed"
	default:
		return runFailedCode, "Report execution failed"
	}
}
