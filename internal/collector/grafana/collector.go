// Package grafana получает данные из Grafana.
package grafana

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/retry"
	"support_bot/internal/pkg/secret"
)

// Настройки Grafana задают режимы, фильтры и ограничения запросов.
const (
	// defaultTimeout — тайм-аут запроса при отсутствии настройки источника.
	defaultTimeout = 30 * time.Second
	// defaultLimit — число событий истории, запрашиваемых при отсутствии параметра limit.
	defaultLimit = 10000

	// colAlertname — имя столбца с названием оповещения.
	colAlertname = "alertname"
	// paramFolder — фильтр по папке правил.
	paramFolder = "folder"
	// paramGroup — фильтр по группе правил.
	paramGroup = "group"
	// paramState — фильтр по состоянию оповещения.
	paramState = "state"
	// modeActive — получение активных экземпляров оповещений.
	modeActive = "active"
	// modeRules — получение правил оповещения.
	modeRules = "rules"
	// modeHistory — получение истории оповещений.
	modeHistory = "history"
)

// allowed перечисляет разрешённые параметры для каждого режима Grafana.
var allowed = map[string][]string{
	modeActive:  {paramFolder, paramGroup, paramState, colAlertname},
	modeRules:   {paramFolder, paramGroup, paramState, colAlertname},
	modeHistory: {"from", "to", "limit", colAlertname},
}

// source содержит адрес, токен и тайм-аут одного сервера Grafana.
type source struct {
	// baseURL — базовый адрес Grafana API.
	baseURL string
	// token — токен доступа к Grafana API.
	token secret.String
	// timeout — ограничение времени запроса.
	timeout time.Duration
}

// Collector получает правила, активные оповещения и историю из Grafana.
type Collector struct {
	// provider хранит подключения к Grafana по имени.
	provider connection.Provider
	// client — HTTP-клиент для запросов к Grafana.
	client *http.Client
	// log — журнал запросов сборщика.
	log *slog.Logger
}

// New создаёт сборщик для настроенных серверов Grafana.
func New(
	grafanas map[string]connection.GrafanaConfig,
	log *slog.Logger,
) *Collector {
	entries := connection.AppendEntries(nil, connection.Grafana, grafanas)

	return NewWithProvider(connection.NewStaticProvider(entries), log)
}

// NewWithProvider создаёт сборщик, который читает настройки при каждом запросе.
func NewWithProvider(
	provider connection.Provider,
	log *slog.Logger,
) *Collector {
	return &Collector{
		provider: provider,
		client: &http.Client{
			Transport: retry.NewRoundTripper(http.DefaultTransport),
		},
		log: log,
	}
}

// rulesResponse описывает ответ Grafana со сгруппированными правилами.
type rulesResponse struct {
	// Status — итог запроса правил.
	Status string `json:"status"`
	// ErrorType — тип ошибки API.
	ErrorType string `json:"errorType"`
	// Error — текст ошибки API.
	Error string `json:"error"`
	// Data — группы правил в ответе API.
	Data struct {
		// Groups — группы правил оповещения.
		Groups []struct {
			// Name — имя группы или правила.
			Name string `json:"name"`
			// File — папка, содержащая группу правил.
			File string `json:"file"`
			// Rules — правила группы.
			Rules []struct {
				// Name — имя группы или правила.
				Name string `json:"name"`
				// State — состояние правила или оповещения.
				State string `json:"state"`
				// Health — состояние проверки правила.
				Health string `json:"health"`
				// LastEvaluation — время последней проверки правила.
				LastEvaluation time.Time `json:"lastEvaluation"`
				// Labels — метки правила или оповещения.
				Labels collector.StringFields `json:"labels"`
				// Alerts — активные экземпляры оповещения.
				Alerts []ruleAlert `json:"alerts"`
			} `json:"rules"`
		} `json:"groups"`
	} `json:"data"`
}

// ruleAlert описывает один экземпляр оповещения правила.
type ruleAlert struct {
	// Labels — метки правила или оповещения.
	Labels collector.StringFields `json:"labels"`
	// Annotations — аннотации экземпляра оповещения.
	Annotations collector.StringFields `json:"annotations"`
	// State — состояние правила или оповещения.
	State string `json:"state"`
	// ActiveAt — время активации оповещения.
	ActiveAt time.Time `json:"activeAt"`
	// Value — значение выражения оповещения.
	Value string `json:"value"`
}

// annotation описывает событие истории оповещений.
type annotation struct {
	// Time — время события истории в миллисекундах Unix.
	Time int64 `json:"time"`
	// TimeEnd — время завершения события в миллисекундах Unix.
	TimeEnd int64 `json:"timeEnd"`
	// AlertName — имя оповещения.
	AlertName string `json:"alertName"`
	// PrevState — предыдущее состояние оповещения.
	PrevState string `json:"prevState"`
	// NewState — новое состояние оповещения.
	NewState string `json:"newState"`
	// Text — текст события истории.
	Text string `json:"text"`
}

// Fetch получает правила или историю Grafana и применяет разрешённые фильтры.
func (c *Collector) Fetch(
	ctx context.Context,
	target, mode string,
	params map[string]string,
) ([]map[string]any, error) {
	cfg, err := connection.GetConfig[connection.GrafanaConfig](
		ctx,
		c.provider,
		connection.Grafana,
		target,
	)
	if errors.Is(err, connection.ErrNotFound) {
		return nil, fmt.Errorf("unknown grafana %q", target)
	}

	if err != nil {
		return nil, fmt.Errorf("grafana %s: %w", target, err)
	}

	src := buildSource(cfg)
	rows, err := c.fetch(ctx, src, target, mode, params, nil)

	return rows, secret.RedactError(err, src.token)
}

// FetchSource получает типизированную таблицу оповещений по снимку Grafana.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[connection.GrafanaConfig](
		req.Connection,
		connection.Grafana,
	)
	if err != nil {
		return nil, err
	}

	src := buildSource(cfg)

	var order collector.ColumnOrder

	switch req.Query {
	case modeActive:
		order.Add(
			colAlertname,
			"state",
			"active_at",
			"value",
			"folder",
			"group",
		)

	case modeRules:
		order.Add(
			"folder",
			"group",
			"rule",
			"state",
			"health",
			"last_evaluation",
			"active_instances",
		)

	case modeHistory:
		order.Add(
			"time",
			"time_end",
			colAlertname,
			"prev_state",
			"new_state",
			"text",
		)
	}

	rows, err := c.fetch(
		ctx,
		src,
		req.Connection.Name,
		req.Query,
		req.Params,
		&order,
	)
	if err != nil {
		return nil, secret.RedactError(err, src.token)
	}

	result, err := table.FromMaps(rows, order.Names)
	if err != nil {
		return nil, secret.RedactError(err, src.token)
	}

	// Все строки могут содержать NULL в колонке времени.
	for i := range result.Columns {
		col := &result.Columns[i]
		switch {
		case req.Query == modeActive && col.Name == "active_at",
			req.Query == modeRules && col.Name == "last_evaluation",
			req.Query == modeHistory && (col.Name == "time" || col.Name == "time_end"):
			col.Type = table.DateTime
		case req.Query == modeRules && col.Name == "active_instances":
			col.Type = table.Integer
		}
	}

	return result, nil
}

func buildSource(cfg connection.GrafanaConfig) source {
	return source{
		baseURL: strings.TrimRight(cfg.URL, "/"),
		token:   cfg.Token,
		timeout: cmp.Or(cfg.Timeout, defaultTimeout),
	}
}

func (c *Collector) fetch(
	ctx context.Context,
	src source,
	target, mode string,
	params map[string]string,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	keys, ok := allowed[mode]
	if !ok {
		return nil, fmt.Errorf(
			"grafana %s: unknown mode %q (active, rules, history)",
			target,
			mode,
		)
	}

	for k := range params {
		if !slices.Contains(keys, k) {
			return nil, fmt.Errorf(
				"grafana %s: parameter %q is not allowed for mode %s",
				target,
				k,
				mode,
			)
		}
	}

	path := "/api/prometheus/grafana/api/v1/rules"

	if mode == modeHistory {
		q, err := historyQuery(params)
		if err != nil {
			return nil, fmt.Errorf("grafana %s: %w", target, err)
		}

		path = "/api/annotations?" + q
	}

	c.log.DebugContext(
		ctx,
		"grafana fetch",
		slog.String("grafana", target),
		slog.String("mode", mode),
	)

	body, code, err := c.get(ctx, src, path)
	if err != nil {
		return nil, fmt.Errorf("grafana %s: %w", target, err)
	}

	var rows []map[string]any

	if mode == modeHistory {
		rows, err = historyRows(body, code, src.token, order != nil)
	} else {
		rows, err = ruleRows(body, code, mode, src.token, params, order)
	}

	if err != nil {
		return nil, fmt.Errorf("grafana %s: %w", target, err)
	}

	if mode == modeHistory {
		rows = slices.DeleteFunc(rows, func(row map[string]any) bool {
			return !matches(row, params, colAlertname)
		})
	}

	return rows, nil
}

// get выполняет HTTP-запрос к Grafana с токеном и тайм-аутом источника.
func (c *Collector) get(
	ctx context.Context,
	src source,
	path string,
) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, src.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		src.baseURL+path,
		http.NoBody,
	)
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+src.token.Value())

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)

	return body, resp.StatusCode, err
}

// ok2xx сообщает, входит ли HTTP-код в диапазон успешных ответов.
func ok2xx(code int) bool { return code >= 200 && code < 300 }

// historyQuery проверяет параметры истории и кодирует границы времени в миллисекундах Unix.
func historyQuery(params map[string]string) (string, error) {
	limit := defaultLimit

	if s, ok := params["limit"]; ok {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return "", fmt.Errorf(
				"parameter limit: positive integer required, got %q",
				s,
			)
		}

		limit = n
	}

	v := url.Values{"type": {"alert"}, "limit": {strconv.Itoa(limit)}}

	for _, k := range []string{"from", "to"} {
		s, ok := params[k]
		if !ok {
			continue
		}

		if _, err := strconv.ParseInt(s, 10, 64); err != nil {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return "", fmt.Errorf(
					"parameter %s: epoch ms or RFC3339 expected: %w",
					k,
					err,
				)
			}

			s = strconv.FormatInt(t.UnixMilli(), 10)
		}

		v.Set(k, s)
	}

	return v.Encode(), nil
}

// httpErr ограничивает текст неуспешного HTTP-ответа в сообщении об ошибке.
func httpErr(code int, body []byte, token secret.String) error {
	return fmt.Errorf(
		"HTTP %d: %.200s",
		code,
		secret.RedactValues(string(body), token),
	)
}

// historyRows преобразует события истории Grafana в строки отчёта.
func historyRows(
	body []byte,
	code int,
	token secret.String,
	typed bool,
) ([]map[string]any, error) {
	if !ok2xx(code) {
		return nil, httpErr(code, body, token)
	}

	var as []annotation

	if err := json.Unmarshal(body, &as); err != nil {
		return nil, fmt.Errorf(
			"HTTP %d, response is not a JSON array: %w: %.200s",
			code,
			err,
			secret.RedactValues(string(body), token),
		)
	}

	rows := make([]map[string]any, 0, len(as))
	for _, a := range as {
		rows = append(rows, map[string]any{
			"time":       fmtMS(a.Time, typed),
			"time_end":   fmtMS(a.TimeEnd, typed),
			colAlertname: alertName(a),
			"prev_state": a.PrevState,
			"new_state":  a.NewState,
			"text":       a.Text,
		})
	}

	return rows, nil
}

// alertName возвращает имя оповещения; если Grafana его не заполнила, берёт имя правила из текста.
func alertName(a annotation) string {
	if a.AlertName != "" {
		return a.AlertName
	}

	name, _, _ := strings.Cut(a.Text, " {")

	return name
}

// ruleRows преобразует группы правил и оповещений Grafana в строки отчёта.
func ruleRows(
	body []byte,
	code int,
	mode string,
	token secret.String,
	params map[string]string,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	var r rulesResponse

	jerr := json.Unmarshal(body, &r)

	switch {
	case jerr == nil && r.Status != "":
		// Prometheus-формат разбираем и при 4xx/5xx: в нём есть текст ошибки.
		if r.Status != "success" {
			return nil, fmt.Errorf(
				"HTTP %d: %s: %s: %.200s",
				code,
				r.ErrorType,
				r.Error,
				secret.RedactValues(string(body), token),
			)
		}

	case !ok2xx(code):
		return nil, httpErr(code, body, token)
	case jerr != nil:
		return nil, fmt.Errorf("HTTP %d, response is not JSON: %w", code, jerr)
	default:
		return nil, fmt.Errorf(
			"HTTP %d, response is not a rules API: %.200s",
			code,
			secret.RedactValues(string(body), token),
		)
	}

	var rows []map[string]any

	for _, g := range r.Data.Groups {
		for _, rule := range g.Rules {
			// Grafana кладёт в alerts и Normal-экземпляры («Normal (MissingSeries)» и т.п.) — активными их не считаем.
			rule.Alerts = slices.DeleteFunc(
				rule.Alerts,
				func(a ruleAlert) bool {
					return strings.HasPrefix(a.State, "Normal")
				},
			)

			if mode == modeRules {
				row := map[string]any{}
				copyLabels(row, rule.Labels.Values)

				row["folder"] = g.File
				row["group"] = g.Name
				row["rule"] = rule.Name
				row["state"] = rule.State
				row["health"] = rule.Health
				row["last_evaluation"] = fmtTime(
					rule.LastEvaluation,
					order != nil,
				)
				row["active_instances"] = len(rule.Alerts)

				if matches(row, params, "rule") {
					rows = append(rows, row)

					if order != nil {
						order.Add(rule.Labels.Names...)
					}
				}

				continue
			}

			for _, a := range rule.Alerts {
				row := map[string]any{}
				copyLabels(row, a.Labels.Values)

				for k, v := range a.Annotations.Values {
					row["annotation_"+k] = v
				}

				row[colAlertname] = rule.Name
				row["state"] = a.State
				row["active_at"] = fmtTime(a.ActiveAt, order != nil)
				row["value"] = a.Value
				row["folder"] = g.File
				row["group"] = g.Name

				if matches(row, params, colAlertname) {
					rows = append(rows, row)

					if order != nil {
						order.Add(a.Labels.Names...)

						for _, name := range a.Annotations.Names {
							order.Add("annotation_" + name)
						}
					}
				}
			}
		}
	}

	return rows, nil
}

// copyLabels добавляет метки оповещения к строке результата.
func copyLabels(row map[string]any, labels map[string]string) {
	for k, v := range labels {
		row[k] = v
	}
}

// fmtTime возвращает nil для отсутствующего времени проверки правила.
func fmtTime(t time.Time, typed bool) any {
	if t.IsZero() {
		return nil
	}

	if typed {
		return t.UTC()
	}

	return t.UTC().Format(time.RFC3339)
}

// fmtMS преобразует миллисекунды Unix в значение времени для отчёта.
func fmtMS(ms int64, typed bool) any {
	if ms == 0 {
		return nil
	}

	return fmtTime(time.UnixMilli(ms), typed)
}

// matches проверяет параметры фильтра для строки результата.
func matches(
	row map[string]any,
	params map[string]string,
	nameCol string,
) bool {
	for _, key := range []string{paramFolder, paramGroup, paramState, colAlertname} {
		want, ok := params[key]
		if !ok {
			continue
		}

		col := key
		if key == colAlertname {
			col = nameCol
		}

		if row[col] != want {
			return false
		}
	}

	return true
}
