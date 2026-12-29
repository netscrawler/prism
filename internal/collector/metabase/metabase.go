// Package metabase получает данные из Metabase.
package metabase

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/retry"

	"github.com/netscrawler/metabase-public-api"
)

// Metabase получает результаты публичных карточек Metabase через HTTP.
type Metabase struct {
	// client выполняет HTTP-запросы к Metabase.
	client *http.Client
}

// New создаёт клиент Metabase с повтором временных ошибок и пятиминутным тайм-аутом.
func New() *Metabase {
	rt := retry.NewRoundTripper(http.DefaultTransport)

	return NewWithClient(&http.Client{Transport: rt, Timeout: 5 * time.Minute})
}

// NewWithClient использует переданный HTTP-клиент для чтения по снимку.
func NewWithClient(client *http.Client) *Metabase {
	return &Metabase{client: client}
}

// FetchSource выполняет карточку по снимку Metabase и сохраняет порядок полей.
func (m *Metabase) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	cfg, err := collector.SourceConfig[connection.MetabaseConfig](
		req.Connection,
		connection.Metabase,
	)
	if err != nil {
		return nil, err
	}

	data, err := m.query(ctx, req.CardUUID, req.Params, cfg)
	if err != nil {
		return nil, err
	}

	var items []json.RawMessage

	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("metabase unmarshal query data: %w", err)
	}

	var order collector.ColumnOrder

	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if string(item) == "null" {
			rows = append(rows, nil)

			continue
		}

		row, err := collector.JSONRecord(item, &order)
		if err != nil {
			return nil, fmt.Errorf("metabase unmarshal query data: %w", err)
		}

		rows = append(rows, row)
	}

	return table.FromMaps(rows, order.Names)
}

func (m *Metabase) query(
	ctx context.Context,
	cardUUID string,
	params map[string]string,
	cfg connection.MetabaseConfig,
) ([]byte, error) {
	var filters []metabase.Filter

	if len(params) > 0 {
		filters = make([]metabase.Filter, 0, len(params))
		for k, v := range params {
			filters = append(filters, metabase.NewCategoryFilter(k, v))
		}
	}

	client := metabase.NewClient(cfg.Domain, m.client)

	data, err := client.CardQuery(ctx, cardUUID, metabase.FormatJSON, filters)
	if err != nil {
		return nil, fmt.Errorf("metabase card query : %w", err)
	}

	return data, nil
}
