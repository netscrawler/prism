package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"prism/internal/export/table"
	"prism/internal/lualang"
	"prism/internal/pkg/httplib"
	"prism/internal/processor/lua"

	engine "github.com/yuin/gopher-lua"
)

type luaTrialRequest struct {
	Code   *string        `json:"code"`
	Inputs jsontext.Value `json:"inputs"`
	Params jsontext.Value `json:"params"`
}

// TrialLua исполняет пример автора без обращения к библиотеке и данным отчёта.
func TrialLua(maxBody int64, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		input, herr := httplib.Decode[luaTrialRequest](
			r,
			min(maxBody, lua.TrialMaxBytes),
		)
		if herr != nil {
			if herr.Code == http.StatusBadRequest {
				herr.Message = "Invalid Lua request"
			}

			herr.WriteCtx(w, r)

			return
		}

		inputs, params, ok := input.tables()
		if !ok {
			httplib.ValidationFailed("Проверьте код, имена, скалярные значения и лимит в 10 000 ячеек.").
				WriteCtx(w, r)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		outputs, err := lua.RunTrial(ctx, *input.Code, inputs, params)

		if r.Context().Err() != nil {
			return
		}

		if err == nil {
			body, marshalErr := marshalTrial(outputs)
			switch {
			case marshalErr != nil:
				err = marshalErr
			case len(body) > lua.TrialMaxBytes:
				err = lua.ErrTrialOutputLimit
			default:
				w.Header().Set("Content-Type", "application/json")

				if _, writeErr := w.Write(body); writeErr != nil {
					log.WarnContext(r.Context(), "write Lua trial response")
				}

				return
			}
		}

		respondJSON(
			w,
			r,
			log,
			http.StatusOK,
			httplib.JSON{"diagnostic": trialDiagnostic(*input.Code, err)},
			"write Lua trial diagnostic",
		)
	}
}

// Для браузера сохраняем вид дат, длительностей и точность больших целых.
func marshalTrial(outputs map[string]*table.Table) ([]byte, error) {
	for _, data := range outputs {
		for _, row := range data.Rows {
			for i, cell := range row {
				switch v := cell.(type) {
				case time.Duration:
					row[i] = v.String()
				case time.Time:
					if data.Columns[i].Type == table.Date {
						row[i] = v.Format(time.DateOnly)
					}

				case int64:
					if v <= -(1<<53) || v >= 1<<53 {
						row[i] = strconv.FormatInt(v, 10)
					}
				}
			}
		}
	}

	return jsonv2.Marshal(httplib.JSON{"outputs": outputs})
}

// Decode уже проверил синтаксис JSON и уникальность имён. UseNumber сохраняет int64 до FromMaps.
func decodeTrialData(raw jsontext.Value, value any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()

	return d.Decode(value) == nil
}

func (in luaTrialRequest) tables() (map[string]*table.Table, *table.Table, bool) {
	var (
		data   map[string][]map[string]any
		params map[string]any
	)

	if in.Code == nil || !decodeTrialData(in.Inputs, &data) || data == nil ||
		!decodeTrialData(in.Params, &params) ||
		params == nil {
		return nil, nil, false
	}

	remaining := lua.TrialMaxCells

	var parameters *table.Table

	if len(params) > 0 {
		parameters = trialTable([]map[string]any{params}, &remaining)
		if parameters == nil {
			return nil, nil, false
		}
	}

	inputs := make(map[string]*table.Table, len(data))
	for name, rows := range data {
		if strings.TrimSpace(name) == "" || rows == nil {
			return nil, nil, false
		}

		inputs[name] = trialTable(rows, &remaining)
		if inputs[name] == nil {
			return nil, nil, false
		}
	}

	return inputs, parameters, true
}

func trialTable(rows []map[string]any, remaining *int) *table.Table {
	columns := make(map[string]bool)
	for _, row := range rows {
		if row == nil {
			return nil
		}

		for name, value := range row {
			if strings.TrimSpace(name) == "" {
				return nil
			}

			switch value.(type) {
			case nil, string, bool, json.Number:
				columns[name] = true
			default:
				return nil
			}
		}
	}

	// FromMaps выделяет полную матрицу даже для разреженного примера.
	*remaining -= max(1, len(rows)) * max(1, len(columns))
	if *remaining < 0 {
		return nil
	}

	result, err := table.FromMaps(rows, nil)
	if err != nil {
		return nil
	}

	return result
}

type luaTrialDiagnostic struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

func trialDiagnostic(code string, err error) luaTrialDiagnostic {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return luaTrialDiagnostic{Message: "Превышено время выполнения (2 с)."}
	case errors.Is(err, lua.ErrProcess):
		return luaTrialDiagnostic{Message: "Функция process вернула ошибку."}
	case errors.Is(err, lua.ErrTrialOutputLimit):
		return luaTrialDiagnostic{
			Message: "Результат превышает 10 000 ячеек или 256 КиБ.",
		}
	}

	failure, ok := errors.AsType[*engine.ApiError](err)
	if !ok {
		return luaTrialDiagnostic{
			Message: "Верните именованные таблицы со строками и скалярными значениями.",
		}
	}

	if failure.Type == engine.ApiErrorSyntax {
		result, analyzeErr := lualang.Analyze(code, nil, false)
		if analyzeErr == nil && result.Diagnostic != nil {
			return luaTrialDiagnostic(*result.Diagnostic)
		}
	}

	// Исключение и стек могут содержать произвольные данные автора.
	diagnostic := luaTrialDiagnostic{Message: "Ошибка выполнения Lua."}
	location, found := strings.CutPrefix(failure.Object.String(), "xf.lua:")

	if !found {
		return diagnostic
	}

	line, reason, _ := strings.Cut(location, ":")
	if n, parseErr := strconv.Atoi(line); parseErr == nil && n > 0 {
		diagnostic.Line = n
	}

	switch {
	case strings.HasPrefix(reason, " params is read-only"):
		diagnostic.Message = "Параметры доступны только для чтения."
	case strings.HasPrefix(reason, " attempt to index"):
		diagnostic.Message = "Не удалось прочитать поле. Проверьте имена таблиц и наличие строк."
	case strings.HasPrefix(reason, " attempt to call"):
		diagnostic.Message = "Вызываемое значение не является функцией."
	case strings.HasPrefix(reason, " cannot perform"):
		diagnostic.Message = "Операция недоступна для этих типов значений."
	}

	return diagnostic
}
