package handlers

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/render/html"
	"prism/internal/models"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func runStatusURL(id uuid.UUID) string {
	return "/api/v1/runs/" + id.String()
}

// DownloadArtifact streams a stored result after checking current access.
func (h *RunsHandler) DownloadArtifact(w http.ResponseWriter, r *http.Request) {
	runID, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	artifactID, ok := common.PathUUID(w, r, common.PathArtifactID)
	if !ok {
		return
	}

	if r.URL.RawQuery != "" {
		httplib.NewHTTPError(http.StatusBadRequest, "unknown_filter", "This route does not accept query parameters").
			WriteCtx(w, r)

		return
	}

	p, ok := principal(w, r)
	if !ok {
		return
	}

	if h.artifacts == nil {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	key := pgtype.UUID{Bytes: runID, Valid: true}
	row, err := h.store.ArtifactForDownload(
		r.Context(),
		sqlcgen.GetRunArtifactForDownloadParams{
			RunID:      key,
			ArtifactID: pgtype.UUID{Bytes: artifactID, Valid: true},
			AccountID:  pgtype.UUID{Bytes: p.AccountID, Valid: true},
			Privileged: auth.IsEditorOrAdmin(p),
		},
	)

	switch {
	case errors.Is(err, models.ErrNotFound):
		httplib.ErrNotFound.WriteCtx(w, r)

		return

	case err != nil:
		h.log.ErrorContext(r.Context(), "read artifact for download failed")
		httplib.ErrInternal.WriteCtx(w, r)

		return

	case row.State == "queued" || row.State == "running":
		httplib.NewHTTPError(http.StatusConflict, "result_not_ready", "Run is not finished").
			WriteCtx(w, r)

		return

	case row.PreviewExpired:
		writeArtifactExpired(w, r)

		return

	case !row.ID.Valid || row.Format == artifact.TableFormat:
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	h.streamArtifact(w, r, sqlcgen.Artifact{
		ID:          row.ID,
		RunID:       key,
		Name:        row.Name,
		ContentType: row.ContentType,
		SizeBytes:   row.SizeBytes,
		ExpiresAt:   row.ExpiresAt,
	})
}

func (h *RunsHandler) openArtifact(
	w http.ResponseWriter,
	r *http.Request,
	metadata sqlcgen.Artifact,
) io.ReadCloser {
	file, err := h.artifacts.Open(metadata, time.Now())
	if errors.Is(err, artifact.ErrExpired) {
		writeArtifactExpired(w, r)

		return nil
	}

	if err != nil {
		httplib.NewHTTPError(http.StatusGone, "result_unavailable", "Artifact file is unavailable").
			WriteCtx(w, r)

		return nil
	}

	return file
}

func (h *RunsHandler) streamArtifact(
	w http.ResponseWriter,
	r *http.Request,
	metadata sqlcgen.Artifact,
) {
	file := h.openArtifact(w, r, metadata)
	if file == nil {
		return
	}

	defer file.Close()

	contentType, params, err := mime.ParseMediaType(metadata.ContentType)
	if err != nil {
		contentType, params = "application/octet-stream", nil
	}

	disposition := mime.FormatMediaType(
		"attachment",
		map[string]string{"filename": metadata.Name},
	)
	header := w.Header()

	if contentType == "text/html" {
		header.Set(
			httplib.XPrismChartHashes,
			strings.Join(html.TrustedChartHashes(), " "),
		)
	}

	header.Set(httplib.ContentDisposition, disposition)
	header.Set(httplib.ContentType, mime.FormatMediaType(contentType, params))
	header.Set(httplib.ContentLength, strconv.FormatInt(metadata.SizeBytes, 10))
	header.Set(httplib.XContentTypeOptions, "nosniff")
	w.WriteHeader(http.StatusOK)

	if r.Method == http.MethodHead {
		return
	}

	if _, err := io.Copy(w, file); err != nil && r.Context().Err() == nil {
		h.log.WarnContext(r.Context(), "stream artifact failed")
	}
}

func writeArtifactExpired(w http.ResponseWriter, r *http.Request) {
	httplib.NewHTTPError(http.StatusGone, "result_expired", "Artifact expired").
		WriteCtx(w, r)
}
