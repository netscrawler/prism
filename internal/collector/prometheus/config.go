package prometheus

import (
	"cmp"
	"net/http"
	"strings"
	"time"

	"prism/internal/connection"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
)

// Значения по умолчанию для HTTP-запросов к Prometheus.
const (
	// defaultTimeout ограничивает запрос 30 секундами при отсутствии настройки.
	defaultTimeout = 30 * time.Second
)

// BasicAuth хранит учётные данные прямого подключения.
type BasicAuth = connection.PrometheusBasicAuth

// Config содержит настройки подключения к Prometheus.
type Config = connection.PrometheusConfig

// GrafanaConfig содержит настройки подключения к Grafana.
type GrafanaConfig = connection.GrafanaConfig

// source хранит готовые параметры запроса к одному источнику.
type source struct {
	// baseURL содержит базовый адрес API.
	baseURL string
	// auth добавляет заголовки авторизации к запросу.
	auth func(*http.Request)
	// credentials маскируются в сообщениях от источника.
	credentials []secret.String
	// timeout ограничивает длительность запроса.
	timeout time.Duration
}

// buildSource готовит прямой доступ или прокси Grafana из проверенных настроек.
func buildSource(c Config, g GrafanaConfig) source {
	if c.Grafana == "" {
		s := source{
			baseURL: strings.TrimRight(c.URL, "/"),
			timeout: cmp.Or(c.Timeout, defaultTimeout),
		}

		switch {
		case c.BearerToken != "":
			s.credentials = []secret.String{c.BearerToken}
			s.auth = func(r *http.Request) { r.Header.Set(httplib.Authorization, "Bearer "+c.BearerToken.Value()) }

		case c.BasicAuth != nil:
			s.credentials = []secret.String{
				c.BasicAuth.Password,
				secret.BasicAuthCredential(
					c.BasicAuth.User,
					c.BasicAuth.Password,
				),
			}
			s.auth = func(r *http.Request) { r.SetBasicAuth(c.BasicAuth.User, c.BasicAuth.Password.Value()) }
		}

		return s
	}

	return source{
		baseURL: strings.TrimRight(
			g.URL,
			"/",
		) + "/api/datasources/proxy/uid/" + c.DatasourceUID,
		auth:        func(r *http.Request) { r.Header.Set(httplib.Authorization, "Bearer "+g.Token.Value()) },
		credentials: []secret.String{g.Token},
		timeout:     cmp.Or(c.Timeout, g.Timeout, defaultTimeout),
	}
}
