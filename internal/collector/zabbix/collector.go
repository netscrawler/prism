// Package zabbix получает данные из Zabbix.
package zabbix

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
)

// Настройки API задают тайм-аут запроса при отсутствии значения источника.
const (
	// defaultTimeout — тайм-аут запроса к Zabbix по умолчанию.
	defaultTimeout = 30 * time.Second
)

var (
	// placeholder находит именованные параметры вида ${name} в запросе.
	placeholder = regexp.MustCompile(`\$\{(\w+)\}`)
	// Ровно один сегмент перед .get: Zabbix отбрасывает всё после второй точки (host.delete.get -> host.delete).
	// readMethod разрешает только читающие методы Zabbix с суффиксом .get.
	readMethod = regexp.MustCompile(`^[a-z]+\.get$`)
)

// source содержит адрес, токен и тайм-аут подключения к Zabbix.
type source struct {
	// endpoint — адрес JSON-RPC API Zabbix.
	endpoint string
	// token — токен доступа к API.
	token secret.String
	// timeout — ограничение времени запроса.
	timeout time.Duration
}

// Collector выполняет читающие запросы к настроенным серверам Zabbix.
type Collector struct {
	// Без retry.NewRoundTripper: он переотправляет уже прочитанное тело POST, повтор ушёл бы пустым.
	// client — HTTP-клиент для JSON-RPC запросов.
	client *http.Client
	// log — журнал запросов сборщика.
	log *slog.Logger
}

// New создаёт клиент JSON-RPC API Zabbix.
func New(log *slog.Logger) *Collector {
	return NewWithClient(&http.Client{}, log)
}

// NewWithClient использует переданную политику перенаправлений.
func NewWithClient(client *http.Client, log *slog.Logger) *Collector {
	return &Collector{client: client, log: log}
}

// request содержит имя метода и параметры JSON-RPC запроса.
type request struct {
	// Method — имя метода Zabbix API.
	Method string `json:"method"`
	// Params — параметры метода.
	Params any `json:"params"`
}

// response содержит результат или ошибку JSON-RPC ответа.
type response struct {
	// Result — успешный результат запроса.
	Result json.RawMessage `json:"result"`
	// Error — ошибка Zabbix API.
	Error *struct {
		// Message — краткое сообщение об ошибке API.
		Message string `json:"message"`
		// Data — подробности ошибки API.
		Data string `json:"data"`
	} `json:"error"`
}

// FetchSource выполняет читающий запрос по снимку Zabbix.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[Config](
		req.Connection,
		connection.Zabbix,
	)
	if err != nil {
		return nil, err
	}

	raw, err := c.fetch(
		ctx,
		req.Connection.Name,
		req.Query,
		req.Params,
		cfg,
	)
	if err != nil {
		return nil, err
	}

	result, err := resultTable(raw)

	return result, secret.RedactError(err, cfg.Token)
}

func (c *Collector) fetch(
	ctx context.Context,
	target, query string,
	params map[string]string,
	cfg Config,
) (json.RawMessage, error) {
	req, err := resolveQuery(query, params)
	if err != nil {
		return nil, fmt.Errorf("zabbix %s: %w", target, err)
	}

	c.log.DebugContext(
		ctx,
		"zabbix fetch",
		slog.String("zabbix", target),
		slog.String("method", req.Method),
	)

	src := source{
		endpoint: strings.TrimRight(cfg.URL, "/") + "/api_jsonrpc.php",
		token:    cfg.Token,
		timeout:  cmp.Or(cfg.Timeout, defaultTimeout),
	}

	raw, err := c.call(ctx, src, req.Method, req.Params)
	if err != nil {
		return nil, fmt.Errorf(
			"zabbix %s: %w",
			target,
			secret.RedactError(err, src.token),
		)
	}

	return raw, nil
}

// ValidateQuery проверяет синтаксис и режим чтения запроса узла Zabbix.
func ValidateQuery(query string) error {
	_, err := checkedQuery(query)

	return err
}

// ValidateRequest проверяет метод и наличие всех параметров запуска.
func ValidateRequest(query string, params map[string]string) error {
	_, err := resolveQuery(query, params)

	return err
}

func resolveQuery(query string, params map[string]string) (request, error) {
	req, err := checkedQuery(query)
	if err != nil {
		return req, err
	}

	req.Params, err = substitute(req.Params, params)

	return req, err
}

func checkedQuery(query string) (request, error) {
	req, err := parseQuery(query)
	if err != nil {
		return req, err
	}

	fields, err := collector.JSONFields(json.RawMessage(query))
	if err != nil {
		return req, err
	}

	for _, field := range fields {
		if field.Name != "method" && field.Name != "params" {
			return req, fmt.Errorf("query: unknown field %q", field.Name)
		}
	}

	switch req.Params.(type) {
	case map[string]any, []any:
	default:
		return req, errors.New("query: params must be an object or array")
	}

	if !readMethod.MatchString(req.Method) {
		return req, fmt.Errorf(
			"method %s is forbidden, only *.get is allowed",
			req.Method,
		)
	}

	return req, nil
}

// parseQuery строго читает JSON-запрос и сохраняет числовые параметры без потери точности.
func parseQuery(query string) (request, error) {
	var req request

	dec := json.NewDecoder(strings.NewReader(query))
	dec.DisallowUnknownFields()
	dec.UseNumber() // иначе time_from превратится в 1.7297e+09

	if err := dec.Decode(&req); err != nil {
		return req, fmt.Errorf("query: %w", err)
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return req, errors.New("query: extra data after JSON object")
	}

	if req.Method == "" {
		return req, errors.New("query: method is not set")
	}

	if req.Params == nil {
		req.Params = map[string]any{}
	}

	return req, nil
}

// substitute рекурсивно заменяет ${name} только в строковых значениях, сохраняя тип остальных параметров.
func substitute(v any, params map[string]string) (any, error) {
	switch x := v.(type) {
	case string:
		var missing string

		out := placeholder.ReplaceAllStringFunc(x, func(m string) string {
			name := placeholder.FindStringSubmatch(m)[1]

			val, ok := params[name]
			if !ok && missing == "" {
				missing = name
			}

			return val
		})

		if missing != "" {
			return nil, fmt.Errorf("no value in params for ${%s}", missing)
		}

		return out, nil

	case map[string]any:
		for k, e := range x {
			r, err := substitute(e, params)
			if err != nil {
				return nil, err
			}

			x[k] = r
		}

	case []any:
		for i, e := range x {
			r, err := substitute(e, params)
			if err != nil {
				return nil, err
			}

			x[i] = r
		}
	}

	return v, nil
}

// call отправляет JSON-RPC запрос с токеном и преобразует ответ Zabbix в строки отчёта.
func (c *Collector) call(
	ctx context.Context,
	src source,
	method string,
	params any,
) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "method": method, "params": params, "id": 1,
	})
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, src.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		src.endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set(httplib.ContentType, "application/json-rpc")
	req.Header.Set(httplib.Authorization, "Bearer "+src.token.Value())

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf(
			"HTTP %d: %.200s",
			resp.StatusCode,
			secret.RedactValues(string(raw), src.token),
		)
	}

	var r response

	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf(
			"HTTP %d, response is not JSON: %w",
			resp.StatusCode,
			err,
		)
	}

	if r.Error != nil {
		return nil, fmt.Errorf("%s: %s", r.Error.Message, r.Error.Data)
	}

	if len(r.Result) == 0 {
		return nil, fmt.Errorf(
			"HTTP %d, no result: %w",
			resp.StatusCode,
			io.ErrUnexpectedEOF,
		)
	}

	return r.Result, nil
}
