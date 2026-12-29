package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"path"
	"strconv"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/exploration"
	"prism/internal/models"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	explorationResource = "exploration"
	draftResource       = "exploration_draft"
	explorationID       = "exploration_id"
)

// ExplorationsHandler обслуживает сохранённые конфигурации без обращения к DuckDB.
type ExplorationsHandler struct {
	store exploration.Storage
	log   *slog.Logger
}

func NewExplorationsHandler(
	store exploration.Storage,
	log *slog.Logger,
) *ExplorationsHandler {
	return &ExplorationsHandler{store: store, log: log}
}

func explorationWriteError(err error, resource, id string) *httplib.HTTPError {
	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		return httplib.VersionConflict(resource, id, conflict.Current)
	}

	return explorationError(err)
}

func explorationError(err error) *httplib.HTTPError {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return httplib.ErrNotFound
	case errors.Is(err, exploration.ErrInvalidDocument):
		return httplib.ValidationFailed(
			"Invalid exploration document or grants",
		)

	default:
		if herr, ok := httperrors.FromDomain(err); ok {
			return herr
		}

		return httplib.ErrInternal
	}
}

// Не возвращаем фрагменты конфигурации в ошибках декодирования.
func decodeExploration[T any](
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
) (T, bool) {
	input, herr := httplib.Decode[T](r, maxBody)
	if herr == nil {
		return input, true
	}

	if herr.Code == http.StatusBadRequest {
		herr = httplib.ErrBadRequest
	}

	herr.WriteCtx(w, r)

	return input, false
}

type explorationBodyKey struct{}

// DecodeExplorationBody проверяет синтаксис и размер до проверки сессии.
func DecodeExplorationBody(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var (
				body any
				ok   bool
			)

			switch path.Base(r.Pattern) {
			case "copy":
				if requireEmptyBody(w, r, maxBody) {
					next.ServeHTTP(w, r)
				}

				return

			case "access":
				body, ok = decodeExploration[exploration.Grants](w, r, maxBody)
			default:
				body, ok = decodeExploration[json.RawMessage](w, r, maxBody)
			}

			if ok {
				ctx := context.WithValue(
					r.Context(),
					explorationBodyKey{},
					body,
				)
				next.ServeHTTP(w, r.WithContext(ctx))
			}
		})
	}
}

func explorationRequest(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, uuid.UUID, bool) {
	actor, ok := principal(w, r)
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}

	hasID := r.PathValue(explorationID) != ""
	bodyAllowed := r.Method == http.MethodPut ||
		r.Method == http.MethodPost && !hasID

	if r.URL.RawQuery != "" || !bodyAllowed && r.ContentLength != 0 {
		httplib.ErrBadRequest.WriteCtx(w, r)

		return uuid.Nil, uuid.Nil, false
	}

	if !hasID {
		return actor.AccountID, uuid.Nil, true
	}

	id, ok := common.PathUUID(w, r, explorationID)

	return actor.AccountID, id, ok
}

func (h *ExplorationsHandler) Draft(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := explorationRequest(w, r)
	if !ok {
		return
	}

	var (
		doc json.RawMessage
		rev int64
		err error
	)

	// If-Match принимает только положительные номера. Пустому черновику соответствует 1.
	if r.Method == http.MethodPut {
		doc, ok = r.Context().Value(explorationBodyKey{}).(json.RawMessage)
		if !ok {
			return
		}

		match, herr := httplib.ParseIfMatch(r, draftResource, actor.String())
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}

		rev, err = h.store.SaveDraft(r.Context(), actor, match, doc)
	} else {
		doc, rev, err = h.store.Draft(r.Context(), actor)
	}

	if err != nil {
		explorationWriteError(err, draftResource, actor.String()).WriteCtx(w, r)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(draftResource, actor.String(), rev))

	respondJSON(w, r, h.log, http.StatusOK, doc, "write exploration draft")
}

func (h *ExplorationsHandler) Read(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := explorationRequest(w, r)
	if !ok {
		return
	}

	var version int64

	if raw := r.PathValue(common.PathVersion); raw != "" {
		var err error

		version, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || version <= 0 {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}
	}

	doc, err := h.store.Read(r.Context(), actor, id, version)
	h.respondDocument(w, r, id, doc, err)
}

func (h *ExplorationsHandler) match(
	r *http.Request,
	actor, id uuid.UUID,
	manage bool,
) (int64, *httplib.HTTPError) {
	current, err := h.store.WriteRevision(r.Context(), actor, id, manage)
	if err != nil {
		return 0, explorationError(err)
	}

	rev, herr := httplib.ParseIfMatch(r, explorationResource, id.String())
	if herr == nil && rev != current {
		return 0, httplib.VersionConflict(
			explorationResource,
			id.String(),
			current,
		)
	}

	return rev, herr
}

func (h *ExplorationsHandler) Save(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := explorationRequest(w, r)
	if !ok {
		return
	}

	input, valid := r.Context().Value(explorationBodyKey{}).(json.RawMessage)
	if !valid {
		return
	}

	if r.Method == http.MethodPost {
		doc, err := h.store.Create(r.Context(), actor, input)
		h.respondDocument(w, r, id, doc, err)

		return
	}

	match, herr := h.match(r, actor, id, false)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	doc, err := h.store.Save(r.Context(), actor, id, match, input)
	h.respondDocument(w, r, id, doc, err)
}

func (h *ExplorationsHandler) Copy(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := explorationRequest(w, r)
	if !ok {
		return
	}

	doc, err := h.store.Copy(r.Context(), actor, id)
	h.respondDocument(w, r, id, doc, err)
}

func (h *ExplorationsHandler) respondDocument(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
	doc exploration.Document,
	err error,
) {
	if err != nil {
		explorationWriteError(
			err,
			explorationResource,
			id.String(),
		).WriteCtx(w, r)

		return
	}

	if r.PathValue(common.PathVersion) == "" {
		w.Header().
			Set(httplib.HeaderETag, httplib.ETag(explorationResource, doc.ID.String(), doc.Revision))
	}

	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated

		w.Header().
			Set(httplib.Location, "/api/v1/explorations/"+doc.ID.String())
	}

	respondJSON(w, r, h.log, status, doc, "write exploration")
}

func (h *ExplorationsHandler) Versions(w http.ResponseWriter, r *http.Request) {
	actor, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, explorationID)
	if !ok {
		return
	}

	page, failure := datasetPage(r)
	if failure != nil || page.Offset > math.MaxInt32 || r.ContentLength != 0 {
		httplib.ErrBadRequest.WriteCtx(w, r)

		return
	}

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1–200, offset проверен выше.
	versions, err := h.store.Versions(
		r.Context(),
		actor.AccountID,
		id,
		int32(page.Limit),
		int32(page.Offset),
	)
	if err != nil {
		explorationError(err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		versions,
		"write exploration versions",
	)
}

func (h *ExplorationsHandler) Access(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := explorationRequest(w, r)
	if !ok {
		return
	}

	var (
		grants exploration.Grants
		rev    int64
		err    error
	)

	if r.Method == http.MethodPut {
		grants, ok = r.Context().Value(explorationBodyKey{}).(exploration.Grants)
		if !ok {
			return
		}

		match, herr := h.match(r, actor, id, true)
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}

		rev, err = h.store.SetAccess(r.Context(), actor, id, match, grants)
	} else {
		grants, rev, err = h.store.Access(r.Context(), actor, id)
	}

	if err != nil {
		explorationWriteError(
			err,
			explorationResource,
			id.String(),
		).WriteCtx(w, r)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(explorationResource, id.String(), rev))

	respondJSON(w, r, h.log, http.StatusOK, grants, "write exploration access")
}
