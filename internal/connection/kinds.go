// Package connection описывает настройки подключений к источникам отчётов.
package connection

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"prism/internal/pkg/secret"
)

// Kind определяет тип подключения.
type Kind string

const (
	// Postgres подключается к PostgreSQL.
	Postgres Kind = "postgres"
	// Grafana подключается к Grafana.
	Grafana Kind = "grafana"
	// Prometheus подключается к Prometheus напрямую или через Grafana.
	Prometheus Kind = "prometheus"
	// Zabbix подключается к API Zabbix.
	Zabbix Kind = "zabbix"
	// HTTP описывает именованный HTTP-источник.
	HTTP Kind = "http"
	// Metabase подключается к Metabase.
	Metabase Kind = "metabase"
	// Jira подключается к Jira.
	Jira Kind = "jira"
	// AppMetrica подключается к API AppMetrica.
	AppMetrica Kind = "appmetrica"

	httpHeaderAuth = "header"
	httpBasicAuth  = "basic"
	httpBearerAuth = "bearer"
)

// Schema описывает свойства вида и выделяет секретные поля.
type Schema struct {
	Required             []string          `json:"required,omitempty"`
	Type                 string            `json:"type"`
	Properties           map[string]Schema `json:"properties,omitempty"`
	AdditionalProperties *Schema           `json:"additionalProperties,omitempty"`
	Secret               bool              `json:"x-secret,omitempty"`
}

var configTypes = map[Kind]reflect.Type{
	Postgres:   reflect.TypeFor[PostgresConfig](),
	Grafana:    reflect.TypeFor[GrafanaConfig](),
	Prometheus: reflect.TypeFor[PrometheusConfig](),
	Zabbix:     reflect.TypeFor[ZabbixConfig](),
	HTTP:       reflect.TypeFor[HTTPConfig](),
	Metabase:   reflect.TypeFor[MetabaseConfig](),
	Jira:       reflect.TypeFor[JiraConfig](),
	AppMetrica: reflect.TypeFor[AppMetricaConfig](),
}

// ConfigType возвращает тип конфигурации вида или nil для неизвестного вида.
func (kind Kind) ConfigType() reflect.Type {
	return configTypes[kind]
}

// Schema возвращает JSON Schema конфигурации зарегистрированного вида.
func (kind Kind) Schema() (Schema, bool) {
	configType := kind.ConfigType()
	if configType == nil {
		return Schema{}, false
	}

	schema := typeSchema(configType)

	schema.Required = map[Kind][]string{
		Postgres:   {"dsn"},
		Grafana:    {"url"},
		HTTP:       {"base_url"},
		Jira:       {"JiraHost", "AuthToken"},
		AppMetrica: {"OAuthToken"},
		Metabase:   {"domain"},
		Zabbix:     {"url", "token"},
		Prometheus: nil,
	}[kind]

	return schema, true
}

// Schemas возвращает определения полей всех видов без настроенных значений.
func Schemas() map[Kind]Schema {
	schemas := make(map[Kind]Schema, len(configTypes))
	for kind := range configTypes {
		schemas[kind], _ = kind.Schema()
	}

	return schemas
}

// Validate проверяет настройки вида и наличие Grafana при маршрутизации через неё.
func (kind Kind) Validate(cfg any, hasGrafana func(string) bool) error {
	configType := kind.ConfigType()
	if configType == nil {
		return fmt.Errorf("unknown connection kind %q", kind)
	}

	if reflect.TypeOf(cfg) != configType {
		return fmt.Errorf("invalid config type for %s", kind)
	}

	switch config := cfg.(type) {
	case HTTPConfig:
		return validateHTTP(config)
	case PrometheusConfig:
		return validatePrometheus(config, hasGrafana)
	case JiraConfig:
		if config.JiraHost != "" && config.AuthToken == "" {
			return errors.New("jira.auth_token: not set")
		}

	case ZabbixConfig:
		switch {
		case config.URL == "":
			return errors.New("url is not set")
		case config.Token == "":
			return errors.New("token is not set")
		}
	}

	return nil
}

// ParseHTTPURL принимает абсолютный URL с HTTP(S) и хостом.
func ParseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("not an absolute http(s) url")
	}

	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return nil, errors.New("invalid http(s) port")
		}
	}

	return u, nil
}

// ValidHTTPAuth сообщает, поддерживается ли способ авторизации HTTP.
func ValidHTTPAuth(auth string) bool {
	return auth == "" || auth == httpBearerAuth || auth == httpBasicAuth ||
		auth == httpHeaderAuth
}

// DuplicateHTTPHeader возвращает повторное имя в стабильном порядке для привязки ошибки к полю.
func DuplicateHTTPHeader(headers map[string]string) string {
	if len(headers) < 2 {
		return ""
	}

	seen := make(map[string]bool, len(headers))
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		key := strings.ToLower(name)
		if seen[key] {
			return name
		}

		seen[key] = true
	}

	return ""
}

func validateHTTP(cfg HTTPConfig) error {
	if _, err := ParseHTTPURL(cfg.BaseURL); err != nil {
		return fmt.Errorf("invalid base_url: %w", err)
	}

	if DuplicateHTTPHeader(cfg.Headers) != "" {
		return errors.New("duplicate HTTP header")
	}

	if !ValidHTTPAuth(cfg.Auth) {
		return fmt.Errorf("unknown auth %q", cfg.Auth)
	}

	if cfg.Auth == httpHeaderAuth && cfg.AuthHeader == "" {
		return errors.New("auth_header is not set")
	}

	return nil
}

func validatePrometheus(
	cfg PrometheusConfig,
	hasGrafana func(string) bool,
) error {
	viaGrafana := cfg.Grafana != "" || cfg.DatasourceUID != ""

	switch {
	case cfg.URL != "" && viaGrafana:
		return errors.New("set either url or grafana + datasource_uid")
	case cfg.URL == "" && !viaGrafana:
		return errors.New("neither url nor grafana + datasource_uid is set")
	case cfg.BearerToken != "" && cfg.BasicAuth != nil:
		return errors.New("bearer_token and basic_auth are mutually exclusive")
	case !viaGrafana:
		return nil
	case cfg.Grafana == "" || cfg.DatasourceUID == "":
		return errors.New(
			"access via Grafana requires both grafana and datasource_uid",
		)

	case hasGrafana == nil || !hasGrafana(cfg.Grafana):
		return fmt.Errorf(
			"grafana %q not found in grafana section",
			cfg.Grafana,
		)
	}

	return nil
}

func typeSchema(fieldType reflect.Type) Schema {
	if fieldType.Kind() == reflect.Pointer {
		fieldType = fieldType.Elem()
	}

	switch fieldType.Kind() {
	case reflect.Struct:
		fields := make(map[string]Schema, fieldType.NumField())

		for field := range fieldType.Fields() {
			name := jsonFieldName(field)
			if name != "" && name != "-" {
				fields[name] = typeSchema(field.Type)
			}
		}

		return Schema{Type: "object", Properties: fields}

	case reflect.Map:
		valueSchema := typeSchema(fieldType.Elem())

		return Schema{Type: "object", AdditionalProperties: &valueSchema}

	case reflect.Bool:
		return Schema{Type: "boolean"}
	case reflect.String:
		return Schema{
			Type:   "string",
			Secret: fieldType == reflect.TypeFor[secret.String](),
		}

	default:
		// Остальные поля текущих конфигураций содержат целые числа (включая time.Duration).
		return Schema{Type: "integer"}
	}
}

func jsonFieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")

	return name
}
