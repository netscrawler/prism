package connection

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrUnsafeProperties помечает безопасную для показа ошибку открытых полей.
var ErrUnsafeProperties = errors.New("invalid public connection properties")

func validateStoredProperties(cfg any) error {
	var rawURL string

	switch c := cfg.(type) {
	case HTTPConfig:
		for header := range c.Headers {
			header = strings.TrimSpace(header)
			switch http.CanonicalHeaderKey(header) {
			case "Authorization", "Proxy-Authorization", "Cookie":
				return fmt.Errorf(
					"%w: use HTTP secret fields for credentials",
					ErrUnsafeProperties,
				)
			}

			if strings.EqualFold(header, c.AuthHeader) {
				return fmt.Errorf(
					"%w: use the token field for the HTTP auth header",
					ErrUnsafeProperties,
				)
			}
		}

		rawURL = c.BaseURL

	case PrometheusConfig:
		rawURL = c.URL
	case GrafanaConfig:
		rawURL = c.URL
	case ZabbixConfig:
		rawURL = c.URL
	case JiraConfig:
		rawURL = c.JiraHost
	case MetabaseConfig:
		rawURL = c.Domain
	}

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
