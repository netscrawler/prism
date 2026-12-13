// Package jira получает данные из Jira.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"

	"support_bot/internal/connection"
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

	rows, err := c.fetch(ctx, jql, params, cfg)

	return rows, secret.RedactError(err, cfg.AuthToken)
}

func (c *Collector) fetch(
	ctx context.Context,
	jql string,
	params map[string]string,
	cfg Config,
) ([]map[string]any, error) {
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

	resp, err := c.do(req, cfg)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var rpl SearchRPL

	err = json.NewDecoder(resp.Body).Decode(&rpl)
	if err != nil {
		return nil, err
	}

	rpl.Flatten()

	return rpl.GetMap(), nil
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
