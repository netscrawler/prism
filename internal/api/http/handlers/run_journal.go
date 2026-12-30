package handlers

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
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

var crossJoinLimitMessage = regexp.MustCompile(
	`^Число пар \([1-9][0-9]{0,18} × [1-9][0-9]{0,18}\) превышает 100 000 строк\. Сократите входные таблицы\.$`,
)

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
	id, ok := common.PathUUID(w, r, common.PathID)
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

	names := []string{"type", "state", "from", "to", "dataset_id"}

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

	if raw := query.Get("dataset_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return filter, invalidRunJournalFilter(
				"Expected UUID for dataset_id",
			)
		}

		filter.DatasetID = pgtype.UUID{Bytes: id, Valid: true}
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
				"dataset",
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
	view := dto.RunViewer{
		DatasetID:      entry.DatasetID,
		DatasetVersion: entry.DatasetVersion,
		DatasetName:    entry.DatasetName,
		ID:             entry.ID,
		ReportID:       entry.ReportID,
		ReportTitle:    entry.ReportTitle,
		Mode:           entry.Mode,
		State:          entry.State,
		CreatedAt:      entry.CreatedAt.UTC(),
		StartedAt: utcRunTime(
			entry.StartedAt,
		),
		FinishedAt:   utcRunTime(entry.FinishedAt),
		Period:       entry.Period,
		ResultTables: entry.ResultTables,
		Artifacts:    make([]dto.RunArtifact, 0, len(entry.Artifacts)),
	}

	for _, file := range entry.Artifacts {
		file.ExpiresAt = file.ExpiresAt.UTC()
		view.Artifacts = append(view.Artifacts, dto.RunArtifact{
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

		view.Error = &dto.RunJournalError{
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

	stringErrors := map[string]string{
		"xf.text.padding":    "Text padding failed",
		"xf.text.reverse":    "Text reversal failed",
		"xf.dt.parse":        "Date and time parsing failed",
		"xf.dt.format":       "Date and time formatting failed",
		"xf.dt.add":          "Date shift failed",
		"xf.dt.trunc":        "Date truncation failed",
		"xf.num.round":       "Numeric rounding failed",
		"xf.num.log":         "Numeric logarithm failed",
		"xf.num.power":       "Numeric power failed",
		"xf.num.bucketize":   "Numeric bucketization failed",
		"xf.num.sqrt":        "Numeric square root failed",
		"xf.num.abs":         "Numeric absolute value failed",
		"xf.num.mod":         "Numeric remainder failed",
		"xf.dt.epoch":        "Unix time conversion failed",
		"xf.dt.bin":          "Time binning failed",
		"xf.dt.tz":           "Time zone conversion failed",
		"xf.dt.diff":         "Date difference failed",
		"xf.dt.extract":      "Date part extraction failed",
		"xf.text.slug":       "Slug conversion failed",
		"xf.text.strip_html": "HTML tag removal failed",
		"xf.text.tocolumns":  "Text to columns failed",
		"xf.text.repeat":     "Text repetition failed",
		"xf.text.base64":     "Base64 conversion failed",
		"xf.text.similarity": "Text similarity failed",
		"xf.url.parse":       "URL parsing failed",
		"xf.hash":            "Field hashing failed",
		"xf.text.match":      "Text search failed",
		"xf.text.replace":    "Text replacement failed",
		"xf.regex":           "Regex replacement failed",
		"xf.regex.extract":   "Regex extraction failed",
		"xf.regex.match":     "Regex search failed",
	}
	nodes := make([]models.RunNodeTelemetry, 0, len(entry.Nodes))

	for _, node := range entry.Nodes {
		node.StartedAt = utcRunTime(node.StartedAt)
		switch {
		case node.Code == "":
			node.Message = ""
		case node.Component == "xf.dt.now" && slices.Contains(
			[]string{"duplicate_field", "table_not_found", "expression_failed"}, node.Code,
		):
			node.Message = "Calculation timestamp failed"
		case node.Component == "xf.num.mod" && (node.Code == "precision_loss" || node.Code == "zero_divisor"):
			node.Message = stringErrors[node.Component]
		case node.Component == "xf.text.base64" && (node.Code == "invalid_base64" || node.Code == "invalid_utf8"):
			node.Message = stringErrors[node.Component]
		case stringErrors[node.Component] != "" && slices.Contains(
			[]string{
				"duplicate_field",
				"field_not_found",
				"table_not_found",
				"string_failed",
			},
			node.Code,
		):
			node.Message = stringErrors[node.Component]

		case node.Component != "xf.join.cross" || node.Code != "cross_join_limit" ||
			!crossJoinLimitMessage.MatchString(node.Message):
			node.Code, node.Message = safeRunJournalError(node.Code)
		}

		nodes = append(nodes, node)
	}

	for i := range entry.Deliveries {
		delivery := &entry.Deliveries[i]

		delivery.CreatedAt = delivery.CreatedAt.UTC()
		delivery.UpdatedAt = delivery.UpdatedAt.UTC()
	}

	return dto.RunFull{
		RunViewer:        view,
		Kind:             entry.Kind,
		ActorID:          entry.ActorID,
		ActorName:        entry.ActorName,
		DocumentSource:   entry.DocumentSource,
		PreviewNode:      entry.PreviewNode,
		ArtifactsExpired: entry.ArtifactsExpired,
		DraftDSL:         entry.DraftDSL,
		ReportRevision:   entry.ReportRevision,
		ReportVersion:    entry.ReportVersion,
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
	case "dataset_failed":
		return code, "Dataset execution failed"
	case "dataset_stale":
		return code, "Dataset refresh failed. Using the last successful result."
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
	case "renderer_unavailable":
		return code, "Report renderer unavailable"
	case "no_artifacts", "render_failed":
		return code, "Report output failed"
	case "delivery_failed":
		return code, "Report delivery failed"
	case "delivery_unknown":
		return code, "Report delivery could not be confirmed"
	case "cleanup_failed":
		return code, "Message could not be deleted"
	case "sample_unavailable":
		return code, "Source sample unavailable"
	case "sample_memory_limit":
		return code, "Source sample memory limit exceeded"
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
