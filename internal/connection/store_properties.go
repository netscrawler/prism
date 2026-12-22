package connection

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"prism/internal/pkg/httplib"
)

// ErrUnsafeProperties помечает безопасную для показа ошибку открытых полей.
var ErrUnsafeProperties = errors.New("invalid public connection properties")

func validateStoredProperties(cfg any) error {
	if c, ok := cfg.(HTTPConfig); ok {
		for header := range c.Headers {
			if err := validatePublicHeader(header, c.AuthHeader); err != nil {
				return err
			}
		}
	}

	_, rawURL := publicURL(cfg)

	return validatePublicURL(rawURL)
}

func redactConfigProperties(cfg any, properties map[string]any) {
	if c, ok := cfg.(HTTPConfig); ok {
		headers := maps.Clone(c.Headers)
		maps.DeleteFunc(headers, func(name, _ string) bool {
			return validatePublicHeader(name, c.AuthHeader) != nil
		})

		properties["headers"] = headers
	}

	field, rawURL := publicURL(cfg)
	if validatePublicURL(rawURL) != nil {
		delete(properties, field)
	}
}

func publicURL(cfg any) (field, rawURL string) {
	const urlField = "url"

	switch c := cfg.(type) {
	case HTTPConfig:
		return "base_url", c.BaseURL
	case PrometheusConfig:
		return urlField, c.URL
	case GrafanaConfig:
		return urlField, c.URL
	case ZabbixConfig:
		return urlField, c.URL
	case JiraConfig:
		return "JiraHost", c.JiraHost
	case MetabaseConfig:
		return "domain", c.Domain
	default:
		return "", ""
	}
}

func validatePublicHeader(header, authHeader string) error {
	header = strings.TrimSpace(header)
	switch http.CanonicalHeaderKey(header) {
	case httplib.Authorization, httplib.ProxyAuthorization, httplib.Cookie:
		return fmt.Errorf(
			"%w: use HTTP secret fields for credentials",
			ErrUnsafeProperties,
		)
	}

	if strings.EqualFold(header, authHeader) {
		return fmt.Errorf(
			"%w: use the token field for the HTTP auth header",
			ErrUnsafeProperties,
		)
	}

	return nil
}

func validatePublicURL(rawURL string) error {
	if rawURL == "" {
		return nil
	}

	u, err := ParseHTTPURL(rawURL)
	if err != nil {
		return fmt.Errorf(
			"%w: use an absolute HTTP(S) URL",
			ErrUnsafeProperties,
		)
	}

	if u.User != nil {
		return fmt.Errorf("%w: URL userinfo is forbidden", ErrUnsafeProperties)
	}

	return nil
}
