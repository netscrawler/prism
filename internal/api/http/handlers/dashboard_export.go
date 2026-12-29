package handlers

import (
	"bytes"
	"errors"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

// Export выгружает данные опубликованных панелей в кабинете.
func (h *DashboardsHandler) Export(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	input, ok := r.Context().Value(dashboardExportKey{}).(*service.DashboardExportRequest)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	data, err := h.manager.Export(r.Context(), id, *input)
	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	writeDashboardFile(w, input.Format, data)
}

// PublicExport проверяет пароль и разрешение ссылки независимо от сессии.
func (h *DashboardsHandler) PublicExport(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")

		if h == nil || r.URL.RawQuery != "" {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		input := decodeReportActionBody[struct {
			service.DashboardExportRequest

			Password string `json:"password"`
		}](w, r, maxBody)
		if input == nil {
			return
		}

		data, err := h.manager.ExportPublic(
			r.Context(),
			r.PathValue("token"),
			input.Password,
			input.DashboardExportRequest,
		)
		if errors.Is(err, service.ErrDashboardPassword) {
			httplib.ErrUnauthorized.WriteCtx(w, r)

			return
		}

		if err != nil {
			h.fail(w, r, uuid.Nil, err)

			return
		}

		writeDashboardFile(w, input.Format, data)
	}
}

func writeDashboardFile(w http.ResponseWriter, format string, data []byte) {
	mimeType := map[string]string{
		"csv":  "text/csv; charset=utf-8",
		"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"png":  "image/png",
		"pdf":  "application/pdf",
		"html": "text/html; charset=utf-8",
	}[format]

	w.Header().Set(httplib.XContentTypeOptions, "nosniff")
	httplib.File(
		w,
		"dashboard."+format,
		bytes.NewReader(data),
		httplib.WithContentType(mimeType),
	)
}
