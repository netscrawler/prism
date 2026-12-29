// Package prometheus получает данные из Prometheus.
package prometheus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/retry"
	"prism/internal/pkg/secret"
)

// Collector выполняет запросы к именованным источникам Prometheus.
type Collector struct {
	// client — HTTP-клиент для запросов с повтором временных ошибок.
	client *http.Client
	// log — журнал предупреждений API.
	log *slog.Logger
}

// New создаёт сборщик для прямых источников Prometheus и источников через Grafana.
func New(log *slog.Logger) *Collector {
	return NewWithClient(&http.Client{
		Transport: retry.NewRoundTripper(http.DefaultTransport),
	}, log)
}

// NewWithClient использует переданную политику перенаправлений.
func NewWithClient(client *http.Client, log *slog.Logger) *Collector {
	return &Collector{client: client, log: log}
}

// apiResponse содержит статус, данные и предупреждения ответа Prometheus API.
type apiResponse struct {
	// Status — итог обработки запроса.
	Status string `json:"status"`
	// ErrorType — тип ошибки API.
	ErrorType string `json:"errorType"`
	// Error — текст ошибки API.
	Error string `json:"error"`
	// Data — результат успешного запроса.
	Data struct {
		// ResultType — вид результата: вектор или временная матрица.
		ResultType string `json:"resultType"`
		// Result — значения временных рядов в JSON.
		Result json.RawMessage `json:"result"`
	} `json:"data"`
	// Warnings — предупреждения API.
	Warnings []string `json:"warnings"`
}

const (
	resultMatrix = "matrix"
)

// sample содержит метки и значения одного временного ряда Prometheus.
type sample struct {
	// Metric — метки временного ряда.
	Metric collector.StringFields `json:"metric"`
	// Value — одно значение для мгновенного запроса.
	Value []any `json:"value"`
	// Values — значения для запроса интервала.
	Values [][]any `json:"values"`
}

// FetchSource выполняет PromQL по снимку источника и его прокси Grafana.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[Config](
		req.Connection,
		connection.Prometheus,
	)
	if err != nil {
		return nil, err
	}

	var grafana GrafanaConfig

	if cfg.Grafana != "" {
		if req.Grafana.Name != cfg.Grafana {
			return nil, fmt.Errorf(
				"prometheus %s: grafana %q is unavailable",
				req.Connection.Name,
				cfg.Grafana,
			)
		}

		grafana, err = collector.SourceConfig[GrafanaConfig](
			req.Grafana,
			connection.Grafana,
		)
		if err != nil {
			return nil, err
		}
	}

	src := buildSource(cfg, grafana)

	var order collector.ColumnOrder

	rows, err := c.fetch(
		ctx,
		src,
		req.Connection.Name,
		req.Query,
		req.Params,
		&order,
	)
	if err != nil {
		return nil, secret.RedactError(err, src.credentials...)
	}

	result, err := table.FromMaps(rows, order.Names)
	if err != nil {
		return nil, secret.RedactError(err, src.credentials...)
	}

	for i := range result.Columns {
		if result.Columns[i].Name == "value" {
			result.Columns[i].Type = table.Number
		}
	}

	return result, nil
}

func (c *Collector) fetch(
	ctx context.Context,
	src source,
	target, query string,
	params map[string]string,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	path, vals, err := buildRequest(query, params)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", target, err)
	}

	ctx, cancel := context.WithTimeout(ctx, src.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, src.baseURL+path+"?"+vals.Encode(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", target, err)
	}

	req.Header.Set(httplib.Accept, "application/json")

	if src.auth != nil {
		src.auth(req)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", target, err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", target, err)
	}

	// Декодируем при любом статусе: Prometheus отдаёт JSON-ошибки с 400/422/503.
	var r apiResponse

	if err = json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf(
			"prometheus %s: HTTP %d, response is not JSON: %w",
			target,
			resp.StatusCode,
			err,
		)
	}

	// JSON без status — не Prometheus API (например, 401 от Grafana: {"message": ...}).
	if r.Status == "" {
		return nil, fmt.Errorf(
			"prometheus %s: HTTP %d: %.200s",
			target,
			resp.StatusCode,
			secret.RedactValues(string(body), src.credentials...),
		)
	}

	if r.Status != "success" {
		return nil, fmt.Errorf(
			"prometheus %s: %s: %s",
			target,
			r.ErrorType,
			r.Error,
		)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf(
			"prometheus %s: HTTP %d",
			target,
			resp.StatusCode,
		)
	}

	if len(r.Warnings) != 0 {
		c.log.WarnContext(ctx, "prometheus returned warnings",
			slog.Int("count", len(r.Warnings)),
		)
	}

	rows, err := toRows(r.Data.ResultType, r.Data.Result, order)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", target, err)
	}

	return rows, nil
}

// toRows разворачивает вектор или матрицу Prometheus в строки с метками и значениями.
func toRows(
	resultType string,
	raw json.RawMessage,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	if resultType != "vector" && resultType != resultMatrix {
		return nil, fmt.Errorf("unsupported result type %q", resultType)
	}

	var series []sample

	if err := json.Unmarshal(raw, &series); err != nil {
		return nil, fmt.Errorf("parse result: %w", err)
	}

	if series == nil {
		return nil, errors.New("missing result array")
	}

	rows := make([]map[string]any, 0, len(series))

	for _, s := range series {
		for _, name := range s.Metric.Names {
			if name == "__name__" {
				name = "metric"
			}

			// Имена вычисляемых колонок имеют приоритет над метками.
			if name != "value" &&
				(name != "timestamp" || resultType != resultMatrix) {
				order.Add(name)
			}
		}

		points := s.Values
		if s.Value != nil {
			points = [][]any{s.Value}
		}

		// Сэмпл native histogram приходит без value/values: одна строка с value=nil.
		if len(points) == 0 {
			points = [][]any{nil}
		}

		for _, p := range points {
			row := make(map[string]any, len(s.Metric.Values)+2)

			for k, v := range s.Metric.Values {
				if k == "__name__" {
					k = "metric"
				}

				row[k] = v
			}

			row["value"] = nil

			if resultType == resultMatrix {
				row["timestamp"] = nil
			}

			if len(p) == 2 {
				if resultType == resultMatrix {
					row["timestamp"] = formatTS(p[0])
				}

				row["value"] = parseValue(p[1])
			}

			rows = append(rows, row)
		}
	}

	if resultType == resultMatrix {
		order.Add("timestamp")
	}

	order.Add("value")

	return rows, nil
}

// formatTS преобразует Unix-время с дробными секундами в момент времени UTC.
func formatTS(v any) any {
	f, ok := v.(float64)
	if !ok {
		return nil
	}

	sec, frac := math.Modf(f)

	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

// parseValue превращает конечное числовое значение Prometheus в float64.
func parseValue(v any) any {
	s, ok := v.(string)
	if !ok {
		return nil
	}

	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}

	return f
}
