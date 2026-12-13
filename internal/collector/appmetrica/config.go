package appmetrica

import (
	"time"

	"support_bot/internal/pkg/secret"
)

// Config задаёт токен и таймаут запросов к AppMetrica.
type Config struct {
	// OAuthToken авторизует запросы к API AppMetrica.
	OAuthToken secret.String `env:"O_AUTH_TOKEN" json:"OAuthToken" yaml:"o_auth_token"`
	// Timeout ограничивает длительность запроса к API.
	Timeout time.Duration `env:"TIMEOUT" json:"Timeout" yaml:"Timeout"`
}
