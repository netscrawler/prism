package httpcoll

import (
	"time"

	"support_bot/internal/pkg/secret"
)

// Config содержит настройки подключения к именованному HTTP-источнику.
type Config struct {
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
