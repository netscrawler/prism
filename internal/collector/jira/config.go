package jira

import (
	"time"

	"support_bot/internal/pkg/secret"
)

// Config задаёт подключение к Jira.
type Config struct {
	// AuthToken авторизует запросы к Jira.
	AuthToken secret.String `env:"AUTH_TOKEN" json:"AuthToken" yaml:"auth_token"`
	// JiraHost задаёт адрес сервера Jira.
	JiraHost string `env:"HOST" json:"JiraHost" yaml:"jira_host"`
	// Timeout ограничивает длительность HTTP-запроса.
	Timeout time.Duration `env:"TIMEOUT" json:"Timeout" yaml:"timeout"`
}
