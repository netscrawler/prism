package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
)

type dashboardVersionMetadata struct {
	RunID     uuid.UUID       `json:"run_id"`
	CreatedAt time.Time       `json:"created_at"`
	Period    json.RawMessage `json:"period"`
	Params    json.RawMessage `json:"params"`
}

// ListDashboardVersions возвращает время, период и параметры версий дашборда.
func (h *ReportsHandler) ListDashboardVersions(
	w http.ResponseWriter,
	r *http.Request,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	reportID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	rows, err := h.reader.ListDashboardVersions(
		r.Context(),
		p,
		reportID,
		r.PathValue("node_id"),
	)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	items := make([]dashboardVersionMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(items, dashboardVersionMetadata{
			RunID:     uuid.UUID(row.RunID.Bytes),
			CreatedAt: row.CreatedAt.Time.UTC(),
			Period:    row.Period,
			Params:    row.Params,
		})
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		items,
		"write dashboard version list",
	)
}

// GetDashboardVersion отдаёт HTML сохранённой версии дашборда.
func (h *ReportsHandler) GetDashboardVersion(
	w http.ResponseWriter,
	r *http.Request,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	reportID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	runID, ok := pathUUID(w, r, "run_id")
	if !ok {
		return
	}

	version, err := h.reader.DashboardVersion(
		r.Context(),
		p,
		reportID,
		r.PathValue("node_id"),
		runID,
	)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	file, err := h.artifacts.OpenDashboard(version.HtmlPath, version.SizeBytes)
	if err != nil {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}
	defer file.Close()

	if err := httplib.WriteDashboardVersion(
		w,
		file,
		version.ScriptHashes,
	); err != nil &&
		r.Context().Err() == nil {
		h.log.WarnContext(r.Context(), "stream dashboard version failed")
	}
}
