// Package config_test проверяет загрузку конфигурации через публичный API.
package config_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"time"

	"prism/internal/config"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	maxbot "prism/internal/max_bot"
	"prism/internal/pkg/retry"
	"prism/internal/pkg/secret"
	"prism/internal/postgres"
	tgbot "prism/internal/tg_bot"
	"prism/internal/web"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fullSecretsConfig создаёт конфигурацию со всеми видами секретов для теста.
func fullSecretsConfig() config.Config {
	cfg := config.Config{
		Database: postgres.Config{
			Password: "db-pass-1",
			DSN:      "postgres://u:dsn-pass-2@h/db",
		},
		TgBot: tgbot.Config{
			TelegramToken: "tg-token-3",
			Proxy:         "http://user:hidden-pass@proxy",
			APIProxy:      "https://url.test/private-path",
		},
		MaxBot: maxbot.Config{Token: "max-token-4"},
		SMTP:   smtp.Config{Password: "smtp-pass-5"},
		SMB:    smb.Config{Password: "smb-pass-6"},
	}

	cfg.Secrets.Key = "secrets-key-14"

	return cfg
}

// allSecrets перечисляет секретные значения для проверки маскирования в журнале.
var allSecrets = []string{
	"db-pass-1",
	"dsn-pass-2",
	"tg-token-3",
	"max-token-4",
	"smtp-pass-5",
	"hidden-pass", "private-path",
	"smb-pass-6",
	"secrets-key-14",
}

// TestLogDoesNotLeakSecrets проверяет маскирование секретов при журналировании конфигурации.
func TestLogDoesNotLeakSecrets(t *testing.T) {
	t.Parallel()

	cfg := fullSecretsConfig()

	for name, newHandler := range map[string]func(*bytes.Buffer) slog.Handler{
		"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
	} {
		var buf bytes.Buffer

		slog.New(newHandler(&buf)).Info("cfg", slog.Any("config", cfg))
		require.Contains(t, buf.String(), "***", name)

		for _, s := range allSecrets {
			assert.NotContains(t, buf.String(), s, name)
		}
	}
}

// TestSecretFieldsAreSecretString: поля с token|password|dsn|secret в имени — только secret.String.
func TestSecretFieldsAreSecretString(t *testing.T) {
	t.Parallel()

	re := regexp.MustCompile(`(?i)token|password|dsn|secret`)
	// исключения: путь поля -> причина. Пока их нет.
	allowed := map[string]string{}

	var walk func(rt reflect.Type, path string, seen map[reflect.Type]bool)

	walk = func(rt reflect.Type, path string, seen map[reflect.Type]bool) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}

		if rt.Kind() != reflect.Struct || seen[rt] {
			return
		}

		seen[rt] = true

		for f := range rt.Fields() {
			p := path + "." + f.Name
			if f.Type.Kind() == reflect.String &&
				f.Type != reflect.TypeFor[secret.String]() &&
				re.MatchString(f.Name) {
				_, ok := allowed[p]
				assert.True(t, ok, "%s must be secret.String", p)
			}

			walk(f.Type, p, seen)
		}
	}

	walk(reflect.TypeFor[config.Config](), "Config", map[reflect.Type]bool{})
}

// loadYAML загружает YAML-конфигурацию из тестовой строки.
func loadYAML(t *testing.T, body string) *config.Config {
	t.Helper()

	path := filepath.Join(t.TempDir(), "c.yaml")
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))

	cfg, err := config.Load(path)
	require.NoError(t, err)

	return cfg
}

// TestConfigSource проверяет выбор БД, включая отсутствие явно заданного файла.
func TestConfigSource(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CONFIG_PATH", "")
	t.Setenv("PRISM_CONFIG_PATH", "")
	t.Setenv("PRISM_DATABASE_HOST", "from-env")
	t.Setenv("PRISM_DATABASE_NAME", "")
	require.NoError(t, os.Unsetenv("PRISM_DATABASE_NAME"))

	cfg, err := config.Load("")
	require.NoError(t, err)
	require.Equal(t, "from-env", cfg.Database.Host)
	require.Equal(t, "prism", cfg.Database.Name)

	for _, name := range []string{"not-found.yaml", "not-found.env"} {
		t.Setenv("PRISM_CONFIG_PATH", name)

		_, err = config.Load("")
		require.ErrorIs(t, err, os.ErrNotExist)
	}

	t.Setenv("PRISM_CONFIG_PATH", "")

	_, err = config.Load("not-found.yaml")
	require.ErrorIs(t, err, os.ErrNotExist)

	t.Setenv("CONFIG_PATH", "restored.yaml")

	_, err = config.Load("")
	require.ErrorContains(t, err, "PRISM_CONFIG_PATH")

	_, err = config.Load("explicit.yaml")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestConfigDatabasePrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CONFIG_PATH", "")
	t.Setenv("PRISM_CONFIG_PATH", "")
	t.Setenv("PRISM_DATABASE_HOST", "process")

	require.NoError(
		t,
		os.WriteFile("config.yaml", []byte("database:\n  host: yaml\n"), 0o600),
	)
	require.NoError(
		t,
		os.WriteFile(".env", []byte("PRISM_DATABASE_HOST=local\n"), 0o600),
	)
	require.NoError(
		t,
		os.WriteFile(
			"selected.env",
			[]byte("PRISM_DATABASE_HOST=selected\n"),
			0o600,
		),
	)

	for _, tc := range []struct{ file, host string }{
		{"", "process"}, {"config.yaml", "process"}, {"selected.env", "selected"},
	} {
		cfg, err := config.Load(tc.file)
		require.NoError(t, err)
		require.Equal(t, tc.host, cfg.Database.Host)
	}
}

// TestPrismConfigPath проверяет переход с сохранением имени существующей БД.
func TestPrismConfigPath(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PRISM_CONFIG_PATH", "selected.env")
	t.Setenv("PRISM_DATABASE_NAME", "from-process")
	require.NoError(
		t,
		os.WriteFile(
			"selected.env",
			[]byte("PRISM_DATABASE_NAME=existing\n"),
			0o600,
		),
	)

	cfg, err := config.Load("")
	require.NoError(t, err)
	require.Equal(t, "existing", cfg.Database.Name)
}

// TestPrismSecretsKey проверяет расшифровку сохранённого до переименования секрета.
func TestPrismSecretsKey(t *testing.T) {
	t.Setenv(
		"PRISM_SECRETS_KEY",
		"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=",
	)

	cfg := loadYAML(t, "{}\n")
	cipher, err := secret.NewCipher(cfg.Secrets.Key.Value())
	require.NoError(t, err)

	plain, err := cipher.Decrypt(
		"token",
		"example.com",
		"AAECAwQFBgcICQoLMWO6bqDTN0fwsvmNttQ8M0BE0O5f",
	)
	require.NoError(t, err)
	require.Equal(t, "value", plain)
}

// TestEnvFileError проверяет, что ошибка разбора не выводит строки с паролем.
func TestEnvFileError(t *testing.T) {
	const canary = "test-bootstrap-canary"

	t.Setenv("CONFIG_PATH", "")

	for _, name := range []string{"", "setup.env", "setup.ENV"} {
		t.Run("file-"+name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("PRISM_CONFIG_PATH", "")

			file := name
			if file == "" {
				file = ".env"
			}

			data := []byte("PRISM_BOOTSTRAP_ADMIN_PASSWORD=\"" + canary)
			require.NoError(t, os.WriteFile(file, data, 0o600))

			_, err := config.Load(name)
			require.Error(t, err)
			require.ErrorContains(t, err, file)
			require.NotContains(t, err.Error(), canary)
		})
	}
}

// TestLoadExport проверяет настройки Chromium и лимит рендеров.
func TestLoadExport(t *testing.T) {
	for _, key := range []string{"PRISM_EXPORT_CHROMIUM_PATH", "PRISM_JOBS_CONCURRENCY"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}

	cfg := loadYAML(t, "{}\n")
	require.Equal(t, 2, cfg.Jobs.Concurrency)
	require.Empty(t, cfg.Export.ChromiumPath)

	cfg = loadYAML(
		t,
		"jobs:\n  concurrency: 4\nexport:\n  chromium_path: /usr/bin/chromium\n",
	)
	require.Equal(t, 4, cfg.Jobs.Concurrency)
	require.Equal(t, "/usr/bin/chromium", cfg.Export.ChromiumPath)

	cfg = loadYAML(t, "jobs:\n  concurrency: 0\n")
	require.ErrorContains(
		t,
		cfg.Validate(),
		"jobs.concurrency: must be positive",
	)
}

func TestLoadReportTimezone(t *testing.T) {
	t.Setenv("PRISM_REPORT_TIMEZONE", "")
	require.NoError(t, os.Unsetenv("PRISM_REPORT_TIMEZONE"))

	cfg := loadYAML(t, "{}\n")
	require.Equal(t, "Europe/Moscow", cfg.ReportTimezone)

	cfg = loadYAML(t, "report_timezone: America/New_York\n")
	require.Equal(t, "America/New_York", cfg.ReportTimezone)

	for _, invalid := range []string{"''", "Local", "Europe/Unknown"} {
		cfg = loadYAML(t, "report_timezone: "+invalid+"\n")
		require.ErrorContains(t, cfg.Validate(), "report_timezone")
	}
}

func TestLoadArtifactSettings(t *testing.T) {
	cfg := loadYAML(t, "{}\n")
	require.Equal(t, config.Default().Storage, cfg.Storage)
	require.Equal(t, config.Default().Run, cfg.Run)
	require.Equal(t, config.Default().Retention, cfg.Retention)

	t.Setenv("PRISM_ARTIFACTS_RETENTION", "12h")

	cfg = loadYAML(t, `
storage:
  path: /var/lib/prism
  max_bytes: 4096
run:
  max_result_bytes: 1024
  workspace_max_bytes: 2048
retention:
  artifacts: 2h
runs:
  retention: 72h
`)
	require.Equal(t, "/var/lib/prism", cfg.Storage.Path)
	require.EqualValues(t, 4096, cfg.Storage.MaxBytes)
	require.EqualValues(t, 1024, cfg.Run.MaxResultBytes)
	require.EqualValues(t, 2048, cfg.Run.WorkspaceMaxBytes)
	require.Equal(t, 12*time.Hour, cfg.Retention.Artifacts)
	require.Equal(t, 72*time.Hour, cfg.Runs.Retention)

	t.Setenv("PRISM_ARTIFACTS_RETENTION", "0s")

	cfg = loadYAML(t, `
web:
  enabled: true
storage:
  path: " "
  max_bytes: -1
run:
  max_result_bytes: 0
  workspace_max_bytes: 0
`)

	err := cfg.Validate()

	for _, field := range []string{
		"storage.path", "storage.max_bytes", "run.max_result_bytes",
		"run.workspace_max_bytes", "retention.artifacts",
	} {
		require.ErrorContains(t, err, field)
	}
}

func TestAuditRetention(t *testing.T) {
	const day = 24 * time.Hour

	cfg := loadYAML(t, "{}\n")
	require.Equal(t, 365*day, cfg.Retention.Audit)
	require.Equal(t, cfg.Retention.Audit, config.Default().Retention.Audit)

	cfg = loadYAML(t, "retention:\n  audit: 8784h\n")
	require.Equal(t, 366*day, cfg.Retention.Audit)

	t.Setenv("PRISM_AUDIT_RETENTION", "8736h")

	cfg = loadYAML(t, "retention:\n  audit: 8760h\n")
	require.Equal(t, 364*day, cfg.Retention.Audit)
	require.ErrorContains(t, cfg.Validate(), "retention.audit")
}

// TestRunRetention проверяет значение по умолчанию и отклонение неположительных сроков.
func TestRunRetention(t *testing.T) {
	t.Setenv("PRISM_RUNS_RETENTION", "")
	require.NoError(t, os.Unsetenv("PRISM_RUNS_RETENTION"))

	cfg := loadYAML(t, "{}\n")
	require.Equal(t, config.Default().Runs.Retention, cfg.Runs.Retention)
	require.Equal(t, 8760*time.Hour, cfg.Runs.Retention)

	const wantError = "runs.retention: must be positive"

	for _, value := range []string{"0s", "-1h"} {
		cfg = loadYAML(t, "runs:\n  retention: "+value+"\n")
		require.ErrorContains(t, cfg.Validate(), wantError)
	}

	for _, value := range []string{"0s", "-1h"} {
		t.Setenv("PRISM_RUNS_RETENTION", value)

		cfg = loadYAML(t, "runs:\n  retention: 72h\n")
		require.ErrorContains(t, cfg.Validate(), wantError)
	}
}

func TestLoadJobs(t *testing.T) {
	for _, key := range []string{
		"PRISM_JOBS_CONCURRENCY", "PRISM_JOBS_QUEUE_SIZE", "PRISM_JOBS_RUN_TIMEOUT",
		"PRISM_JOBS_QUEUE_TIMEOUT", "PRISM_JOBS_SHUTDOWN_TIMEOUT",
	} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}

	cfg := loadYAML(t, "{}\n")
	require.Equal(t, config.Default().Jobs, cfg.Jobs)
	require.Equal(t, 2, cfg.Jobs.Concurrency)
	require.Equal(t, 100, cfg.Jobs.QueueSize)
	require.Equal(t, 5*time.Minute, cfg.Jobs.RunTimeout)
	require.Equal(t, 10*time.Minute, cfg.Jobs.QueueTimeout)
	require.Equal(t, 30*time.Second, cfg.Jobs.ShutdownTimeout)

	cfg = loadYAML(
		t,
		"jobs:\n  queue_size: 12\n  run_timeout: 7m\n  queue_timeout: 8m\n  shutdown_timeout: 45s\n",
	)
	require.Equal(t, 12, cfg.Jobs.QueueSize)
	require.Equal(t, 7*time.Minute, cfg.Jobs.RunTimeout)
	require.Equal(t, 8*time.Minute, cfg.Jobs.QueueTimeout)
	require.Equal(t, 45*time.Second, cfg.Jobs.ShutdownTimeout)

	cfg = loadYAML(
		t,
		"jobs:\n  queue_size: 0\n  run_timeout: -1s\n  queue_timeout: 0s\n  shutdown_timeout: 0s\n",
	)
	for _, key := range []string{"queue_size", "run_timeout", "queue_timeout", "shutdown_timeout"} {
		require.ErrorContains(
			t,
			cfg.Validate(),
			"jobs."+key+": must be positive",
		)
	}

	t.Setenv("PRISM_JOBS_QUEUE_SIZE", "14")
	t.Setenv("PRISM_JOBS_RUN_TIMEOUT", "2m")
	t.Setenv("PRISM_JOBS_QUEUE_TIMEOUT", "3m")
	t.Setenv("PRISM_JOBS_SHUTDOWN_TIMEOUT", "1m")

	cfg = loadYAML(t, "jobs:\n  queue_size: 12\n")
	require.Equal(t, 14, cfg.Jobs.QueueSize)
	require.Equal(t, 2*time.Minute, cfg.Jobs.RunTimeout)
	require.Equal(t, 3*time.Minute, cfg.Jobs.QueueTimeout)
	require.Equal(t, time.Minute, cfg.Jobs.ShutdownTimeout)
}

// TestLoadDeliveryDelays проверяет загрузку интервалов повторной доставки.
func TestLoadDeliveryDelays(t *testing.T) {
	cfg := loadYAML(t, "delivery:\n  retry:\n    delays: [2s, 3s]\n")
	assert.Equal(
		t,
		retry.Delays{2 * time.Second, 3 * time.Second},
		cfg.Delivery.Retry.Delays,
	)

	cfg = loadYAML(t, "{}\n")
	assert.Equal(
		t,
		retry.Delays{time.Second, 5 * time.Second, 15 * time.Second},
		cfg.Delivery.Retry.Delays,
	)

	cfg = loadYAML(t, "delivery:\n  retry:\n    delays: []\n")
	assert.Empty(t, cfg.Delivery.Retry.Delays)
}

func TestExplorationIdleTimeout(t *testing.T) {
	t.Setenv("PRISM_EXPLORATION_IDLE_TIMEOUT", "")
	require.NoError(t, os.Unsetenv("PRISM_EXPLORATION_IDLE_TIMEOUT"))
	require.Equal(
		t,
		config.Default().ExplorationIdleTimeout,
		loadYAML(t, "{}").ExplorationIdleTimeout,
	)
	require.Equal(
		t,
		time.Hour,
		loadYAML(t, "exploration_idle_timeout: 1h").ExplorationIdleTimeout,
	)
	require.ErrorContains(
		t,
		loadYAML(t, "exploration_idle_timeout: 0s").Validate(),
		"exploration_idle_timeout: must be positive",
	)
}

// TestLoadMetricsAddrDefault проверяет адрес сервера метрик по умолчанию.
func TestLoadMetricsAddrDefault(t *testing.T) {
	cfg := loadYAML(t, "{}\n")
	assert.Equal(t, "127.0.0.1:9090", cfg.Metrics.Addr)
	assert.False(t, cfg.Metrics.Enabled)

	cfg = loadYAML(t, "metrics:\n  enabled: true\n")
	assert.True(t, cfg.Metrics.Enabled)
}

func TestLoadIgnoresLegacySourceSettings(t *testing.T) {
	t.Setenv("METABASE_DOMAIN", "https://legacy.example")
	t.Setenv("JIRA_TIMEOUT", "invalid duration")
	t.Setenv("APP_METRICA_TIMEOUT", "invalid duration")

	cfg := loadYAML(t, `metabase_domain: https://legacy.example
appmetrica:
  o_auth_token: legacy-token
  Timeout: invalid duration
jira:
  jira_host: https://legacy.example
databases:
  analytics:
    dsn: postgres://user:legacy-password@host/db
    max_conns: invalid integer
grafana:
  ops:
    unsupported: field
prometheus:
  primary:
    timeout: invalid duration
zabbix:
  production:
    timeout: invalid duration
http_sources:
  billing:
    unknown: field
extra_setting: ignored
database:
  host: database.example
  user: prism
  name: prism
telegram:
  telegram_token: test-token
`)
	require.NoError(t, cfg.Validate())
	require.Equal(t, "database.example", cfg.Database.Host)
	require.Equal(t, "test-token", cfg.TgBot.TelegramToken.Value())
}

// validMinimal — дефолтный конфиг без необязательных секций.
func validMinimal() config.Config {
	c := *config.Default()

	c.SMTP, c.SMB, c.MaxBot = smtp.Config{}, smb.Config{}, maxbot.Config{}

	return c
}

// TestValidate проверяет ошибки для неверных настроек приложения.
func TestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name задаёт имя тестового случая.
		name string
		// mutate меняет конфигурацию для тестового случая.
		mutate func(*config.Config)
		// wantErr задаёт ожидаемый текст ошибки.
		wantErr []string
	}{
		{name: "минимальный конфиг", mutate: func(*config.Config) {}},
		{
			name:   "нет полей database",
			mutate: func(c *config.Config) { c.Database = postgres.Config{} },
			wantErr: []string{
				"database.host",
				"database.user",
				"database.name",
			},
		},
		{
			name: "старые настройки проверяются только при переносе",
			mutate: func(c *config.Config) {
				c.SMTP.Host = "smtp"
				c.SMB.Active = true
				c.MaxBot.Enabled = true
			},
		},
		{
			name:   "smb выключен с мусором",
			mutate: func(c *config.Config) { c.SMB = smb.Config{Address: "a"} },
		},
		{
			name:    "secrets key 16 байт",
			mutate:  func(c *config.Config) { c.Secrets.Key = "AAAAAAAAAAAAAAAAAAAAAA==" },
			wantErr: []string{"PRISM_SECRETS_KEY", "32 bytes"},
		},
		{
			name: "secrets key 32 байта",
			mutate: func(c *config.Config) {
				c.Secrets.Key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			},
		},
		{
			name:    "web включён без public_origin",
			mutate:  func(c *config.Config) { c.Web.Enabled = true },
			wantErr: []string{"web.public_origin"},
		},
		{
			name: "web плохой CIDR",
			mutate: func(c *config.Config) {
				c.Web = web.Config{
					Enabled:        true,
					PublicOrigin:   "https://web.example.com",
					TrustedProxies: []string{"10.0.0.0/33"},
				}
			},
			wantErr: []string{"web.trusted_proxies"},
		},
		{
			name: "две ошибки разом",
			mutate: func(c *config.Config) {
				c.Web.Enabled = true
				c.Web.TrustedProxies = []string{"bad"}
			},
			wantErr: []string{"web.public_origin", "web.trusted_proxies"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := validMinimal()
			tt.mutate(&cfg)

			err := cfg.Validate()
			if len(tt.wantErr) == 0 {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)

			for _, s := range tt.wantErr {
				assert.ErrorContains(t, err, s)
			}
		})
	}
}

// TestLoadLDAPConfig проверяет загрузку секции и маскирование bind-пароля.
func TestLoadLDAPConfig(t *testing.T) {
	cfg := loadYAML(
		t,
		"web:\n  ldap:\n    servers: [ad.example.com:636]\n    mode: ldaps\n    base_dn: dc=example,dc=com\n    bind_dn: cn=svc,dc=example,dc=com\n    bind_password: ldap-secret-17\n",
	)
	require.NotNil(t, cfg.Web.LDAP)
	require.Equal(t, "ldaps", cfg.Web.LDAP.Mode)
	require.Equal(t, []string{"ad.example.com:636"}, cfg.Web.LDAP.Servers)
	require.Equal(t, "sAMAccountName", cfg.Web.LDAP.EffectiveLoginAttribute())
	require.Equal(t, "5s", cfg.Web.LDAP.EffectiveTimeout().String())
	require.Equal(t, "***", secret.Redact("ldap-secret-17"))
}

func TestLegacyIntegrationImportSources(t *testing.T) {
	t.Setenv("PRISM_TELEGRAM_TOKEN", "old-tg")
	t.Setenv("PRISM_PROXY", "http://secret:private-auth@proxy:8080")
	t.Setenv("PRISM_MAX_ENABLED", "true")
	t.Setenv("PRISM_MAX_TOKEN", "old-max")
	t.Setenv("PRISM_ALERTS_CHAT_ID", "-98")
	t.Setenv("PRISM_ALERTS_THREAD_ID", "25")
	t.Setenv("PRISM_SMTP_SERV", "relay.example.test")
	t.Setenv("PRISM_SMTP_PASSWORD", "mail-secret")
	t.Setenv("PRISM_SMB_ACTIVE", "true")
	t.Setenv("PRISM_SMB_PASSWORD", "share-secret")

	cfg := loadYAML(t, `
telegram:
  api_proxy: https://telegram.test
  bot_poll: 13s
max:
  api_proxy: https://max.test
  bot_poll: 21s
smtp:
  host: old.example.test
  email: sender@example.test
  port: "465"
smb:
  address: files.example.test:445
  user: reports
  share: daily
`)
	require.Equal(t, "https://telegram.test", cfg.TgBot.APIProxy.Value())
	require.Equal(t, "old-tg", cfg.TgBot.TelegramToken.Value())
	require.Equal(t, "13s", cfg.TgBot.BotPoll.String())
	require.Equal(t, "***", secret.Redact("private-auth"))
	require.Equal(t, "https://max.test", cfg.MaxBot.APIProxy.Value())
	require.Equal(t, "old-max", cfg.MaxBot.Token.Value())
	require.True(t, cfg.MaxBot.Enabled)
	require.Equal(t, "21s", cfg.MaxBot.BotPoll.String())
	require.Equal(t, int64(-98), cfg.Alerts.ChatID)
	require.Equal(t, 25, cfg.Alerts.ThreadID)
	require.Equal(t, "relay.example.test", cfg.SMTP.Host)
	require.Equal(t, "mail-secret", cfg.SMTP.Password.Value())
	require.True(t, cfg.SMB.Active)
	require.Equal(t, "files.example.test:445", cfg.SMB.Address)
	require.Equal(t, "share-secret", cfg.SMB.Password.Value())
}
