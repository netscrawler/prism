package handlers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/integration"
	"prism/internal/pkg/httplib"
)

const (
	integrationResource = "integration"
)

// Integrations обслуживает настройки канала. Проверка и запись используют одинаковый ввод.
func Integrations(
	service *integration.Service,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "Unexpected query parameters").
				WriteCtx(w, r)

			return
		}

		channel := r.PathValue("channel")
		ctx := r.Context()

		var (
			state integration.State
			err   error
		)

		switch r.Method {
		case http.MethodPost, http.MethodPut:
			revision, herr := httplib.ParseIfMatch(
				r,
				integrationResource,
				channel,
			)
			if herr != nil {
				herr.WriteCtx(w, r)

				return
			}

			input, herr := decodeIntegration(r, maxBody)
			if herr != nil {
				herr.WriteCtx(w, r)

				return
			}

			if r.Method == http.MethodPut {
				state, err = service.Save(ctx, channel, revision, input)
			} else {
				state, err = service.Check(ctx, channel, revision, input)
			}

		default:
			state, err = service.Get(ctx, channel)
		}

		if err != nil {
			integrationError(err, channel, state.Revision).WriteCtx(w, r)

			return
		}

		if r.Method == http.MethodPost {
			if state.Checked == nil {
				w.WriteHeader(http.StatusNoContent)
			} else {
				respondJSON(
					w,
					r,
					log,
					http.StatusOK,
					state.Checked,
					"write checked bot",
				)
			}

			return
		}

		w.Header().
			Set(httplib.HeaderETag, httplib.ETag(integrationResource, channel, state.Revision))
		respondJSON(
			w,
			r,
			log,
			http.StatusOK,
			state,
			"write integration settings",
		)
	}
}

func decodeIntegration(
	r *http.Request,
	maxBody int64,
) (integration.Input, *httplib.HTTPError) {
	// Только пропуск секрета разрешает сохранить прежний. null и пустая строка недопустимы.
	request, herr := httplib.Decode[struct {
		integration.Input

		Password jsontext.Value `json:"password"`
		Token    jsontext.Value `json:"token"`
	}](r, maxBody)
	if herr != nil {
		if herr.Code == http.StatusBadRequest {
			herr = httplib.NewHTTPError(
				herr.Code,
				herr.Kind,
				"Invalid integration request body",
			)
		}

		return integration.Input{}, herr
	}

	if !decodeSecret(request.Password, &request.Input.Password) ||
		!decodeSecret(request.Token, &request.Input.Token) {
		return integration.Input{}, httplib.ValidationFailed(
			"Expected a non-empty secret",
		)
	}

	return request.Input, nil
}

func decodeSecret(raw jsontext.Value, value *string) bool {
	return raw == nil ||
		raw.Kind() == '"' && json.Unmarshal(raw, value) == nil && *value != ""
}

func integrationError(
	err error,
	channel string,
	revision int64,
) *httplib.HTTPError {
	switch {
	case errors.Is(err, integration.ErrChannel):
		return httplib.ErrNotFound
	case errors.Is(err, integration.ErrConflict):
		return httplib.VersionConflict(integrationResource, channel, revision)
	case errors.Is(err, integration.ErrInvalid):
		return httplib.ValidationFailed("Invalid integration settings")
	case errors.Is(err, integration.ErrPasswordRequired):
		return httplib.NewHTTPError(
			http.StatusUnprocessableEntity,
			"password_required",
			"Enter a password or token for this destination",
		)

	case errors.Is(err, integration.ErrCheck):
		return httplib.NewHTTPError(
			http.StatusUnprocessableEntity,
			"check_failed",
			"Integration check failed",
		)

	case errors.Is(err, integration.ErrKey):
		return httplib.NewHTTPError(
			http.StatusServiceUnavailable,
			"secrets_key_unavailable",
			"Secrets key unavailable",
		)

	default:
		return httplib.ErrInternal
	}
}
