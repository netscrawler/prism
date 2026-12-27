package config

import (
	"time"

	apihttp "prism/internal/api/http"
	"prism/internal/audit"
	maxbot "prism/internal/max_bot"
	"prism/internal/metrics"
	"prism/internal/pkg/logger"
	"prism/internal/pkg/retry"
	"prism/internal/postgres"
	"prism/internal/runlog"
	tgbot "prism/internal/tg_bot"
	"prism/internal/web"
)

// Default создаёт пример конфигурации со значениями по умолчанию.
func Default() *Config {
	return &Config{
		Jobs:           defaultJobs(),
		ReportTimezone: defaultReportTimezone,
		Run: runConfig{
			MaxResultBytes:    defaultResultMaxBytes,
			WorkspaceMaxBytes: defaultWorkspaceBytes,
		},
		Storage: storageConfig{MaxBytes: defaultStorageMaxBytes},
		Retention: retentionConfig{
			Artifacts: defaultArtifactTTL,
			Audit:     audit.MinRetention,
		},
		Log: logger.LogConfig{
			Level:   "prod",
			File:    "./log.log",
			Output:  []string{"stdout"},
			Format:  "text",
			Exclude: []string{"time"},
		},
		Database: postgres.Config{
			Port:            5432,
			Host:            "localhost",
			User:            "postgres",
			Password:        "postgres",
			Name:            "prism",
			SSL:             "disable",
			MaxConns:        10,
			MaxIdleConns:    5,
			MaxConnLifeTime: 30 * time.Minute,
			MaxConnIdleTime: 2 * time.Minute,
			DatabaseConnect: 30 * time.Second,
		},
		TgBot: tgbot.Config{
			TelegramToken: "telegram_bot_token",
			BotPoll:       30 * time.Second,
		},
		MaxBot: maxbot.Config{
			Token:       "max_bot_token",
			CleanUpTime: 0,
			BotPoll:     0,
			APIProxy:    "",
			Enabled:     false,
		},
		Timeout: timeout{
			Shutdown: 10 * time.Second,
		},
		HTTP: apihttp.Config{
			Host:              "127.0.0.1",
			Port:              8080,
			ReadTimeout:       5 * time.Second,
			ReadHeaderTimeout: 5 * time.Second,
			WriteTimeout:      6 * time.Minute,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    1 << 20,
			MaxBodyBytes:      10 << 20,
		},
		Web: web.Config{CookieSecure: true},
		Delivery: delivery{Retry: deliveryRetry{
			Delays: retry.Delays{
				time.Second,
				5 * time.Second,
				15 * time.Second,
			},
		}},
		Runs:    runlog.Config{Retention: runlog.DefaultRetention},
		Metrics: metrics.Config{Enabled: true, Addr: "127.0.0.1:9090"},
		Alerts: runlog.AlertsConfig{
			ChatID:   13141412432,
			ThreadID: 12,
		},
	}
}
