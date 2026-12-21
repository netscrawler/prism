package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/lualang"
	"prism/internal/pkg/httplib"
)

type luaEditorRequest struct {
	Code   *string `json:"code"`
	Cursor *int    `json:"cursor"`
	Format bool    `json:"format"`
}

// AnalyzeLua проверяет текст редактора без запуска и сохранения скрипта.
func AnalyzeLua(maxBody int64, log *slog.Logger) http.HandlerFunc {
	maxBody = min(maxBody, 256<<10)

	return func(w http.ResponseWriter, r *http.Request) {
		input, herr := httplib.Decode[luaEditorRequest](r, maxBody)
		if herr != nil {
			// Ошибка разбора JSON может содержать фрагмент кода.
			if herr.Code == http.StatusBadRequest {
				herr.Message = "Invalid Lua request"
			}

			herr.WriteCtx(w, r)

			return
		}

		if input.Code == nil {
			httplib.ValidationFailed("Expected code").WriteCtx(w, r)

			return
		}

		result, err := lualang.Analyze(*input.Code, input.Cursor, input.Format)
		if err != nil {
			httplib.ValidationFailed("Invalid cursor position").WriteCtx(w, r)

			return
		}

		respondJSON(w, r, log, http.StatusOK, result, "write Lua analysis")
	}
}
