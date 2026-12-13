package zabbix

import (
	"time"

	"support_bot/internal/pkg/secret"
)

// Config задаёт URL, токен и таймаут источника Zabbix.
type Config struct {
	// URL указывает адрес сервера Zabbix.
	URL string `comment:"URL фронтенда Zabbix" json:"url" yaml:"url"`
	// Token авторизует вызовы API Zabbix.
	Token secret.String `comment:"API-токен (роль с allow list *.get)" json:"token" yaml:"token"`
	// Timeout ограничивает длительность вызова API.
	Timeout time.Duration `comment:"Таймаут запроса (по умолчанию 30s)" json:"timeout" yaml:"timeout"`
}
