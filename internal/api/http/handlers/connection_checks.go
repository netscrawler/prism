package handlers

import (
	"net/http"
	"strconv"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/connection"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// TestSaved проверяет сохранённое подключение.
func (h *ConnectionsHandler) TestSaved(w http.ResponseWriter, r *http.Request) {
	if !h.allowCheck(w, r) {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathConnectionID)
	if !ok {
		return
	}

	result, err := h.service.TestSaved(r.Context(), id)
	if err != nil {
		connectionError(h.log, r, id, err).WriteCtx(w, r)

		return
	}

	h.writeCheckResult(w, r, result)
}

// TestUnsaved проверяет подключение с настройками из запроса.
func (h *ConnectionsHandler) TestUnsaved(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !h.allowCheck(w, r) {
		return
	}

	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	result, err := h.service.TestUnsaved(r.Context(), input)
	if err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	h.writeCheckResult(w, r, result)
}

func (h *ConnectionsHandler) allowCheck(
	w http.ResponseWriter,
	r *http.Request,
) bool {
	p, ok := principal(w, r)
	if !ok {
		return false
	}

	allowed, retry := h.checkLimiter.Allow(p.AccountID)
	if !allowed {
		w.Header().Set(httplib.RetryAfter, strconv.Itoa(int(retry.Seconds())))
		httperrors.RateLimited().WriteCtx(w, r)
	}

	return allowed
}

func (h *ConnectionsHandler) writeCheckResult(
	w http.ResponseWriter,
	r *http.Request,
	result connection.CheckResult,
) {
	body := dto.ConnectionCheckResponse{
		OK:        result.Code == "",
		LatencyMS: result.LatencyMS,
	}
	if result.Code != "" {
		body.Error = &dto.ConnectionCheckError{
			Code:    result.Code,
			Message: result.Code.Error(),
		}
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		body,
		"write connection check response",
	)
}
