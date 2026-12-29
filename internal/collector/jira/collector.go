// Package jira получает данные из Jira.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/retry"
	"prism/internal/pkg/secret"
)

// Collector выполняет JQL-запросы к Jira.
type Collector struct {
	// client выполняет HTTP-запросы с повтором временных ошибок.
	client *http.Client
}

// New создаёт клиент Jira с повтором временных HTTP-ошибок.
func New() *Collector {
	rt := retry.NewRoundTripper(http.DefaultTransport)

	return NewWithClient(&http.Client{Transport: rt})
}

// NewWithClient использует переданный HTTP-клиент для чтения по снимку.
func NewWithClient(client *http.Client) *Collector {
	return &Collector{client: client}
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
	req.Header.Set(httplib.Authorization, "Bearer "+cfg.AuthToken.Value())
	req.Header.Set(httplib.Accept, "application/json")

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
