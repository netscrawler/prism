package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"
)

// ErrSourceSecretUnavailable означает, что запрошенный секрет источника недоступен.
var ErrSourceSecretUnavailable = errors.New("source secret is unavailable")

// ErrPostgresSyntax обозначает SQLSTATE 42601 без текста запроса и данных драйвера.
var ErrPostgresSyntax = errors.New("PostgreSQL syntax error")

// SourceRequest содержит принятый снимок подключения и параметры запроса узла.
type SourceRequest struct {
	Connection  connection.Entry
	Query       string
	Params      map[string]string
	Options     json.RawMessage
	Secret      string
	BoundSecret *SourceSecret `json:"-"`
	CardUUID    string
	// Grafana нужна источнику Prometheus, который обращается к прокси Grafana.
	Grafana connection.Entry
}

// SourceSecret хранит расшифрованные учётные данные HTTP-источника в памяти.
type SourceSecret struct {
	Value secret.String
	Host  string
}

// SourceFetcher выполняет запрос узла по принятому снимку.
type SourceFetcher interface {
	FetchSource(context.Context, SourceRequest) (*table.Table, error)
}

// SourceConfig извлекает настройки из снимка для выбранного вида источника.
func SourceConfig[T any](
	entry connection.Entry,
	kind connection.Kind,
) (T, error) {
	cfg, ok := entry.Config.(T)
	if !ok || entry.Kind != kind {
		return cfg, fmt.Errorf(
			"%s connection %q is unavailable",
			kind,
			entry.Name,
		)
	}

	return cfg, nil
}
