// Package appmetrica получает данные из AppMetrica.
package appmetrica

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/retry"
	"support_bot/internal/pkg/secret"
)

// Collector получает отчёты и список приложений через API AppMetrica.
type Collector struct {
	// provider возвращает учётные данные и настройки таймаута.
	provider connection.Provider
	// client выполняет HTTP-запросы с повтором временных ошибок.
	client *http.Client

	// log записывает события запросов к API.
	log *slog.Logger
}

// NewCollector создаёт коллектор с повтором временных HTTP-ошибок.
func NewCollector(cfg *Config, log *slog.Logger) *Collector {
	return NewWithProvider(connection.NewStaticProvider([]connection.Entry{{
		Kind: connection.AppMetrica, Name: connection.DefaultName, Config: *cfg,
	}}), log)
}

// NewWithProvider создаёт коллектор, читающий настройки перед каждым запросом.
func NewWithProvider(
	provider connection.Provider,
	log *slog.Logger,
) *Collector {
	rt := retry.NewRoundTripper(http.DefaultTransport)

	return &Collector{
		provider: provider,
		client:   &http.Client{Transport: rt},
		log:      log,
	}
}

// Fetch загружает отчёт по URL и преобразует JSON или CSV в строки данных.
func (c *Collector) Fetch(
	ctx context.Context,
	target string,
	params map[string]string,
) ([]map[string]any, error) {
	cfg, err := connection.GetConfig[Config](
		ctx, c.provider, connection.AppMetrica, connection.DefaultName,
	)
	if err != nil {
		return nil, err
	}

	rows, err := c.fetch(ctx, target, params, cfg, nil)

	return rows, secret.RedactError(err, cfg.OAuthToken)
}

// FetchSource получает отчёт с токеном из принятого снимка AppMetrica.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[Config](
		req.Connection,
		connection.AppMetrica,
	)
	if err != nil {
		return nil, err
	}

	var order collector.ColumnOrder

	rows, err := c.fetch(ctx, req.CardUUID, req.Params, cfg, &order)
	if err != nil {
		return nil, secret.RedactError(err, cfg.OAuthToken)
	}

	result, err := table.FromMaps(rows, order.Names)

	return result, secret.RedactError(err, cfg.OAuthToken)
}

func (c *Collector) fetch(
	ctx context.Context,
	target string,
	params map[string]string,
	cfg Config,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		target,
		http.NoBody,
	)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()

	for k, v := range params {
		q.Set(k, v)
	}

	req.URL.RawQuery = q.Encode()

	if order == nil {
		c.log.DebugContext(
			ctx,
			"making request",
			"url",
			secret.RedactValues(req.URL.String(), cfg.OAuthToken),
		)
	} else {
		c.log.DebugContext(ctx, "making request")
	}

	raw, err := c.do(req, cfg)
	if err != nil {
		return nil, err
	}
	defer raw.Body.Close()

	if order == nil {
		c.log.DebugContext(
			ctx,
			"parsing response",
			"status",
			secret.RedactValues(raw.Status, cfg.OAuthToken),
		)
	} else {
		c.log.DebugContext(ctx, "parsing response", "status", raw.StatusCode)
	}

	mediaType, _, err := mime.ParseMediaType(raw.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}

	switch mediaType {
	case "application/json":
		return c.processJSONResponse(raw, order)
	case "text/csv", "application/csv":
		return c.processCSVResponse(raw, order)
	default:
		return nil, fmt.Errorf("unexpected content type: %s", mediaType)
	}
}

// GetApplications возвращает доступные пользователю приложения AppMetrica.
func (c *Collector) GetApplications(
	ctx context.Context,
) ([]SupportedApplications, error) {
	cfg, err := connection.GetConfig[Config](
		ctx, c.provider, connection.AppMetrica, connection.DefaultName,
	)
	if err != nil {
		return nil, err
	}

	apps, err := c.getApplications(ctx, cfg)

	return apps, secret.RedactError(err, cfg.OAuthToken)
}

func (c *Collector) getApplications(
	ctx context.Context,
	cfg Config,
) ([]SupportedApplications, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"https://api.appmetrica.yandex.ru/management/v1/applications",
		http.NoBody,
	)
	if err != nil {
		return nil, err
	}

	resp, err := c.do(req, cfg)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var appResp GetMyApplicationResponse

	err = json.NewDecoder(resp.Body).Decode(&appResp)
	if err != nil {
		return nil, err
	}

	var apps []SupportedApplications

	for _, v := range appResp.Applications {
		apps = append(apps, SupportedApplications{
			AppName: v.Name,
			ID:      v.ID,
		})
	}

	if len(apps) == 0 {
		return nil, errors.New("no applications found")
	}

	return apps, nil
}

// do добавляет OAuth-токен и принимает только успешный ответ API.
func (c *Collector) do(req *http.Request, cfg Config) (*http.Response, error) {
	req.Header.Set("Authorization", "OAuth "+cfg.OAuthToken.Value())

	client := *c.client

	client.Timeout = cfg.Timeout

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()

		return nil, fmt.Errorf("unexpected status: %s", resp.Status)
	}

	return resp, nil
}

// processJSONResponse сопоставляет значения измерений и метрик с именами из запроса.
func (c *Collector) processJSONResponse(
	resp *http.Response,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	var report ReportDataResponse

	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		return nil, err
	}

	if order != nil {
		order.Add(report.Query.Dimensions...)
		order.Add(report.Query.Metrics...)
	}

	result := make([]map[string]any, 0, len(report.Data))

	// API возвращает значения отдельно от имён колонок; отсутствующие значения остаются nil.
	for _, row := range report.Data {
		m := make(map[string]any)

		for i, name := range report.Query.Dimensions {
			if i < len(row.Dimensions) {
				m[name] = row.Dimensions[i].Name
			} else {
				m[name] = nil
			}
		}

		for i, name := range report.Query.Metrics {
			switch {
			case i >= len(row.Metrics):
				m[name] = nil
			case row.Metrics[i] != nil:
				m[name] = *row.Metrics[i]
			case order == nil:
				m[name] = float64(0)
			default:
				m[name] = nil
			}
		}

		result = append(result, m)
	}

	return result, nil
}

// processCSVResponse читает CSV с возможным BOM и дополняет короткие строки nil.
func (c *Collector) processCSVResponse(
	resp *http.Response,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	reader := bufio.NewReader(resp.Body)

	// Удаляем UTF-8 BOM, который часто добавляет AppMetrica
	bom, err := reader.Peek(3)
	if err == nil && bytes.Equal(bom, []byte{0xEF, 0xBB, 0xBF}) {
		if _, discardErr := reader.Discard(3); discardErr != nil {
			return nil, fmt.Errorf("discard bom: %w", discardErr)
		}
	}

	csvReader := csv.NewReader(reader)

	// Иногда CSV от API может содержать большие поля
	csvReader.FieldsPerRecord = -1
	csvReader.TrimLeadingSpace = true

	headers, err := csvReader.Read()
	if err == io.EOF {
		return []map[string]any{}, nil
	}

	if err != nil {
		return nil, err
	}

	// Чистим заголовки
	for i := range headers {
		headers[i] = strings.TrimSpace(headers[i])
	}

	if order != nil {
		order.Add(headers...)
	}

	result := make([]map[string]any, 0)

	for {
		record, err := csvReader.Read()

		if err == io.EOF {
			break
		}

		if err != nil {
			return nil, err
		}

		row := make(map[string]any, len(headers))

		for i, header := range headers {
			if i < len(record) {
				row[header] = record[i]
			} else {
				row[header] = nil
			}
		}

		result = append(result, row)
	}

	return result, nil
}
