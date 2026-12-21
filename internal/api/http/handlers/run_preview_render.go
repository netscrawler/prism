package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"prism/internal/db/sqlcgen"
	"prism/internal/export/render/html"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/jackc/pgx/v5/pgtype"
)

type previewLayoutBody struct {
	NodeID string           `json:"node_id"`
	Title  runValue[string] `json:"title"`
	Layout json.RawMessage  `json:"layout"`
}

// RenderPreview возвращает изолируемый HTML по доступному автору артефакту.
func (h *RunsHandler) RenderPreview(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		id, ok := pathUUID(w, r, "id")
		if !ok {
			return
		}

		p, ok := principal(w, r)
		if !ok {
			return
		}

		body, failure := httplib.Decode[previewLayoutBody](r, maxBody)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		if r.URL.RawQuery != "" || body.NodeID == "" || len(body.Layout) == 0 ||
			body.Layout[0] != '{' {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected node_id and layout").
				WriteCtx(w, r)

			return
		}

		if h.artifacts == nil {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		row, err := h.store.PreviewForRender(
			r.Context(),
			id,
			p.AccountID,
			body.NodeID,
		)
		switch {
		case errors.Is(err, models.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)

			return

		case err != nil:
			httplib.ErrInternal.WriteCtx(w, r)

			return

		case row.Expired:
			writeArtifactExpired(w, r)

			return

		case !row.ExpiresAt.Valid:
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		key := pgtype.UUID{Bytes: id, Valid: true}
		file := h.openArtifact(w, r, sqlcgen.Artifact{
			ID:        key,
			RunID:     key,
			SizeBytes: row.SizeBytes,
			ExpiresAt: row.ExpiresAt,
		})

		if file == nil {
			return
		}

		defer file.Close()

		result, err := service.RenderPreviewLayout(
			r.Context(),
			row.Snapshot,
			file,
			body.Title.value,
			body.Layout,
		)
		switch {
		case errors.Is(err, models.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)
		case !row.ExpiresAt.Time.After(time.Now()):
			writeArtifactExpired(w, r)
		case err != nil:
			httplib.NewHTTPError(http.StatusUnprocessableEntity, "render_failed", "Не удалось отрисовать макет на выборке. Проверьте настройки блоков.").
				WriteCtx(w, r)

		default:
			hashes := html.ChartScriptHashes(result.ScriptHashes)
			respondJSON(
				w,
				r,
				h.log,
				http.StatusOK,
				httplib.JSON{
					"html":          string(result.HTML),
					"script_hashes": append([]string{}, hashes...),
				},
				"write preview layout",
			)
		}
	}
}
