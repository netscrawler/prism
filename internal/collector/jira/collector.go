// Package jira получает данные из Jira.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/retry"
	"support_bot/internal/pkg/secret"
)

// Collector выполняет JQL-запросы к Jira.
type Collector struct {
	// provider возвращает адрес Jira, токен и таймаут.
	provider connection.Provider
	// client выполняет HTTP-запросы с повтором временных ошибок.
	client *http.Client
}

// New создаёт клиент Jira с заданными настройками.
func New(cfg Config) *Collector {
	return NewWithProvider(connection.NewStaticProvider([]connection.Entry{{
		Kind: connection.Jira, Name: connection.DefaultName, Config: cfg,
	}}))
}

// NewWithProvider создаёт коллектор, читающий настройки перед каждым запросом.
func NewWithProvider(provider connection.Provider) *Collector {
	rt := retry.NewRoundTripper(http.DefaultTransport)

	return &Collector{provider: provider, client: &http.Client{Transport: rt}}
}

// Fetch возвращает найденные задачи и метаданные поиска по JQL.
func (c *Collector) Fetch(
	ctx context.Context,
	jql string,
	params map[string]string,
) ([]map[string]any, error) {
	cfg, err := connection.GetConfig[Config](
		ctx, c.provider, connection.Jira, connection.DefaultName,
	)
	if err != nil {
		return nil, err
	}

	resp, err := c.search(ctx, jql, params, cfg)
	if err != nil {
		return nil, secret.RedactError(err, cfg.AuthToken)
	}
	defer resp.Body.Close()

	var rpl SearchRPL

	if err := json.NewDecoder(resp.Body).Decode(&rpl); err != nil {
		return nil, secret.RedactError(err, cfg.AuthToken)
	}

	rpl.Flatten()

	return rpl.GetMap(), nil
}

// FetchSource выполняет JQL по снимку Jira и возвращает таблицу задач.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[Config](req.Connection, connection.Jira)
	if err != nil {
		return nil, err
	}

	result, err := c.searchTable(ctx, req.CardUUID, req.Params, cfg)

	return result, secret.RedactError(err, cfg.AuthToken)
}

func (c *Collector) searchTable(
	ctx context.Context,
	jql string,
	params map[string]string,
	cfg Config,
) (*table.Table, error) {
	resp, err := c.search(ctx, jql, params, cfg)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var rpl struct {
		Issues []json.RawMessage `json:"issues"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&rpl); err != nil {
		return nil, err
	}

	var order collector.ColumnOrder

	rows := make([]map[string]any, 0, len(rpl.Issues))
	for _, issue := range rpl.Issues {
		row, err := collector.JSONRow(issue, "value", &order, "fields")
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
	}

	return table.FromMaps(rows, order.Names)
}

func (c *Collector) search(
	ctx context.Context,
	jql string,
	params map[string]string,
	cfg Config,
) (*http.Response, error) {
	u, err := url.Parse(cfg.JiraHost)
	if err != nil {
		return nil, err
	}

	u.Path = path.Join(u.Path, "rest/api/2/search")

	q := u.Query()
	q.Set("jql", jql)

	for k, v := range params {
		q.Set(k, v)
	}

	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		u.String(),
		http.NoBody,
	)
	if err != nil {
		return nil, err
	}

	return c.do(req, cfg)
}

// do авторизует запрос и проверяет успешный HTTP-статус.
func (c *Collector) do(req *http.Request, cfg Config) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+cfg.AuthToken.Value())
	req.Header.Set("Accept", "application/json")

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
