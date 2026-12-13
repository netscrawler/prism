package connection

import (
	"encoding/json"
	"fmt"
	"time"

	"support_bot/internal/pkg/secret"
)

// PostgresConfig задаёт подключение и ограничения SQL-запросов к PostgreSQL.
type PostgresConfig struct {
	// DSN содержит строку подключения к PostgreSQL.
	DSN secret.String `comment:"DSN подключения к Postgres" json:"dsn" yaml:"dsn"`
	// ReadOnly включает режим только чтения; nil означает значение по умолчанию true.
	ReadOnly *bool `comment:"Только чтение (по умолчанию true)" json:"read_only" yaml:"read_only"`
	// StatementTimeout ограничивает длительность SQL-запроса.
	StatementTimeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s)" json:"statement_timeout" yaml:"statement_timeout"`
	// MaxConns ограничивает число соединений в пуле.
	MaxConns int32 `comment:"Максимум соединений в пуле (по умолчанию 4)" json:"max_conns" yaml:"max_conns"`
}

// HTTPConfig содержит настройки подключения к именованному HTTP-источнику.
type HTTPConfig struct {
	// BaseURL — базовый HTTP-адрес источника.
	BaseURL string `comment:"Базовый URL источника (http/https)" json:"base_url" yaml:"base_url"`
	// Auth — способ авторизации.
	Auth string `comment:"Авторизация: bearer, basic или header (пусто — без неё)" json:"auth" yaml:"auth"`
	// Token — токен для авторизации.
	Token secret.String `comment:"Токен для bearer и header" json:"token" yaml:"token"`
	// User — имя пользователя для базовой авторизации.
	User string `comment:"Пользователь для basic" json:"user" yaml:"user"`
	// Password — пароль для базовой авторизации.
	Password secret.String `comment:"Пароль для basic" json:"password" yaml:"password"`
	// AuthHeader — имя заголовка для передачи токена.
	AuthHeader string `comment:"Имя заголовка для auth: header" json:"auth_header" yaml:"auth_header"`
	// Headers — дополнительные заголовки запроса.
	Headers map[string]string `comment:"Дополнительные заголовки (токены — только через token)" json:"headers" yaml:"headers"`
	// Timeout — тайм-аут запроса.
	Timeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s)" json:"timeout" yaml:"timeout"`
}

// JiraConfig задаёт подключение к Jira.
type JiraConfig struct {
	// AuthToken авторизует запросы к Jira.
	AuthToken secret.String `env:"AUTH_TOKEN" json:"AuthToken" yaml:"auth_token"`
	// JiraHost задаёт адрес сервера Jira.
	JiraHost string `env:"HOST" json:"JiraHost" yaml:"jira_host"`
	// Timeout ограничивает длительность HTTP-запроса.
	Timeout time.Duration `env:"TIMEOUT" json:"Timeout" yaml:"timeout"`
}

// AppMetricaConfig задаёт токен и таймаут запросов к AppMetrica.
type AppMetricaConfig struct {
	// OAuthToken авторизует запросы к API AppMetrica.
	OAuthToken secret.String `env:"O_AUTH_TOKEN" json:"OAuthToken" yaml:"o_auth_token"`
	// Timeout ограничивает длительность запроса к API.
	Timeout time.Duration `env:"TIMEOUT" json:"Timeout" yaml:"Timeout"`
}

// ZabbixConfig задаёт URL, токен и таймаут источника Zabbix.
type ZabbixConfig struct {
	// URL указывает адрес сервера Zabbix.
	URL string `comment:"URL фронтенда Zabbix" json:"url" yaml:"url"`
	// Token авторизует вызовы API Zabbix.
	Token secret.String `comment:"API-токен (роль с allow list *.get)" json:"token" yaml:"token"`
	// Timeout ограничивает длительность вызова API.
	Timeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s)" json:"timeout" yaml:"timeout"`
}

// PrometheusBasicAuth задаёт учётные данные для HTTP Basic-аутентификации.
type PrometheusBasicAuth struct {
	// User содержит имя пользователя.
	User string `comment:"Пользователь" json:"user" yaml:"user"`
	// Password содержит пароль пользователя.
	Password secret.String `comment:"Пароль" json:"password" yaml:"password"`
}

// PrometheusConfig задаёт прямое подключение к Prometheus либо доступ через Grafana.
type PrometheusConfig struct {
	// URL указывает прямой адрес Prometheus.
	URL string `comment:"URL Prometheus (прямой доступ)" json:"url" yaml:"url"`
	// BearerToken содержит токен для прямого подключения.
	BearerToken secret.String `comment:"Bearer-токен (необязательно, не вместе с basic_auth)" json:"bearer_token" yaml:"bearer_token"`
	// BasicAuth содержит учётные данные для прямого подключения.
	BasicAuth *PrometheusBasicAuth `comment:"Basic-авторизация (необязательно, не вместе с bearer_token)" json:"basic_auth" yaml:"basic_auth"`
	// Grafana называет запись Grafana, через которую доступен источник.
	Grafana string `comment:"Имя записи из секции grafana (доступ через datasource proxy)" json:"grafana" yaml:"grafana"`
	// DatasourceUID указывает источник Prometheus внутри Grafana.
	DatasourceUID string `comment:"UID datasource Prometheus в Grafana" json:"datasource_uid" yaml:"datasource_uid"`
	// Timeout ограничивает длительность запроса.
	Timeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s, для grafana-записи — таймаут Grafana)" json:"timeout" yaml:"timeout"`
}

// GrafanaConfig задаёт подключение к Grafana для запросов Prometheus.
type GrafanaConfig struct {
	// URL указывает адрес Grafana.
	URL string `comment:"URL Grafana" json:"url" yaml:"url"`
	// Token авторизует запросы через Grafana.
	Token secret.String `comment:"Токен service account (роль Viewer)" json:"token" yaml:"token"`
	// Timeout ограничивает запросы к Grafana.
	Timeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s)" json:"timeout" yaml:"timeout"`
}

// MetabaseConfig задаёт адрес сервера Metabase.
type MetabaseConfig struct {
	Domain string `json:"domain"`
}

// UnmarshalJSON принимает также имена полей прежнего JSON-конфига PostgreSQL.
func (c *PostgresConfig) UnmarshalJSON(data []byte) error {
	type config PostgresConfig

	decoded := struct {
		*config

		OldReadOnly         *bool          `json:"ReadOnly"`
		OldStatementTimeout *time.Duration `json:"StatementTimeout"`
		OldMaxConns         *int32         `json:"MaxConns"`
	}{config: (*config)(c)}

	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("decode postgres config: %w", err)
	}

	if decoded.OldReadOnly != nil {
		c.ReadOnly = decoded.OldReadOnly
	}

	if decoded.OldStatementTimeout != nil {
		c.StatementTimeout = *decoded.OldStatementTimeout
	}

	if decoded.OldMaxConns != nil {
		c.MaxConns = *decoded.OldMaxConns
	}

	return nil
}
