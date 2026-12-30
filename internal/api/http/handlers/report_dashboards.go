package handlers

import (
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// ListDashboardVersions возвращает метаданные сохранённых версий дашборда.
func (h *ReportsHandler) ListDashboardVersions(
	w http.ResponseWriter,
	r *http.Request,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	reportID, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	rows, err := h.reader.ListDashboardVersions(
		r.Context(),
		p,
		reportID,
		r.PathValue(common.PathNodeID),
	)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	items := make([]dto.DashboardVersionMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(items, dto.DashboardVersionMetadata{
			ReportRevision: row.ReportRevision,
			RunID:          uuid.UUID(row.RunID.Bytes),
			CreatedAt:      row.CreatedAt.Time.UTC(),
			Period:         row.Period,
			Params:         row.Params,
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

	reportID, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	runID, ok := common.PathUUID(w, r, common.PathRunID)
	if !ok {
		return
	}

	version, err := h.reader.DashboardVersion(
		r.Context(),
		p,
		reportID,
		r.PathValue(common.PathNodeID),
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

	if err := httplib.WriteDashboard(
		w,
		file,
		version.ScriptHashes,
	); err != nil &&
		r.Context().Err() == nil {
		h.log.WarnContext(r.Context(), "stream dashboard version failed")
	}
}
