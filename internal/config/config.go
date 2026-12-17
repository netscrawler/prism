// Package config загружает и проверяет настройки приложения.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	apihttp "support_bot/internal/api/http"
	"support_bot/internal/audit"
	"support_bot/internal/delivery/smb"
	"support_bot/internal/delivery/smtp"
	maxbot "support_bot/internal/max_bot"
	"support_bot/internal/metrics"
	"support_bot/internal/pkg/logger"
	"support_bot/internal/pkg/retry"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/postgres"
	"support_bot/internal/processor/duck"
	"support_bot/internal/runlog"
	tgbot "support_bot/internal/tg_bot"
	"support_bot/internal/web"

	"github.com/ilyakaznacheev/cleanenv"
	"github.com/joho/godotenv"

	_ "time/tzdata" // База IANA для сборок без системного tzdata.
)

// Config объединяет настройки доставки, API и хранилища.
type Config struct {
	// Log задаёт формат и уровень журналирования.
	Log logger.LogConfig `comment:"Настройки логгирования" yaml:"log"`
	// Database задаёт подключение к основной БД приложения.
	Database postgres.Config `comment:"Настройки подключения к Postgres" yaml:"database"`
	// TgBot задаёт настройки Telegram-бота.
	TgBot tgbot.Config `comment:"Настройки Telegram-бота.\nИспользуется для приема команд и отправки уведомлений." yaml:"telegram"`
	// Timeout задаёт таймауты работы приложения.
	Timeout timeout `comment:"Настройка таймаутов" yaml:"timeout"`
	// SMB задаёт настройки файловой шары SMB.
	SMB smb.Config `comment:"Настройки подключения к SMB (Samba) файловой шаре.\nИспользуется для чтения и/или записи файлов на сетевой ресурс.\nПоддерживается аутентификация по логину/паролю." yaml:"smb"`
	// SMTP задаёт настройки почтовой доставки.
	SMTP smtp.Config `comment:"Настройки SMTP-сервера.\nИспользуется для отправки email-уведомлений и отчетов.\nПоддерживается аутентификация по логину и паролю." yaml:"smtp"`
	// MaxBot задаёт настройки бота Max.
	MaxBot maxbot.Config `comment:"Настройка Max бота" yaml:"max"`
	// HTTP задаёт настройки HTTP-сервера.
	HTTP apihttp.Config `comment:"Настройки публичного HTTP API." yaml:"http"`
	// Alerts задаёт настройки оповещений о запусках.
	Alerts runlog.AlertsConfig `comment:"Уведомления администраторов о сбоях отчётов." yaml:"alerts"`
	// Runs задаёт настройки хранения истории запусков.
	Runs runlog.Config `comment:"Журнал запусков отчётов." yaml:"runs"`
	// Jobs задаёт лимиты выполнения запусков.
	Jobs jobs `comment:"Выполнение запусков отчётов." yaml:"jobs"`
	// ReportTimezone задаёт часовой пояс отчётов и расписаний.
	ReportTimezone string `comment:"Часовой пояс отчётов и расписаний (IANA)." env:"REPORT_TIMEZONE" yaml:"report_timezone"`
	// DuckDB задаёт лимиты DuckDB для каждого запуска графа.
	DuckDB duck.Config `comment:"Настройки DuckDB для запуска графа." yaml:"duckdb"`
	// Run задаёт параметры рабочих каталогов запусков.
	Run runConfig `comment:"Рабочие каталоги запусков графа." yaml:"run"`
	// Storage задаёт каталог и общую квоту хранилища результатов.
	Storage storageConfig `comment:"Хранилище результатов запусков." yaml:"storage"`
	// Retention задаёт сроки хранения файлов и журнала аудита.
	Retention retentionConfig `comment:"Сроки хранения результатов запусков и журнала аудита." yaml:"retention"`
	// Export задаёт параметры постраничного рендера.
	Export exportConfig `comment:"Экспорт отчётов." yaml:"export"`
	// Delivery задаёт настройки повторов доставки.
	Delivery delivery `comment:"Доставка отчётов." yaml:"delivery"`
	// Secrets задаёт ключ шифрования секретов.
	Secrets secrets `comment:"Шифрование секретов в БД." yaml:"secrets"`
	// Web задаёт настройки личного кабинета.
	Web web.Config `comment:"Личный кабинет (веб-интерфейс и HTTP API /api/v1)." yaml:"web"`
	// Metrics задаёт адрес и настройки сервера метрик.
	Metrics metrics.Config `comment:"Сервер /metrics, /healthz и /readyz." yaml:"metrics"`
}

const (
	defaultJobsConcurrency  = 2
	defaultJobsQueueSize    = 100
	defaultJobsRunTimeout   = 5 * time.Minute
	defaultJobsQueueTimeout = 10 * time.Minute
	defaultJobsShutdown     = 30 * time.Second
	defaultReportTimezone   = "Europe/Moscow"
	defaultStorageMaxBytes  = 10 << 30
	defaultResultMaxBytes   = 100 << 20
	defaultWorkspaceBytes   = 1 << 30
	defaultArtifactTTL      = 24 * time.Hour
)

type jobs struct {
	Concurrency     int           `comment:"Лимит параллельных запусков."                                                                        env:"JOBS_CONCURRENCY"      yaml:"concurrency"`
	QueueSize       int           `comment:"Сколько запусков могут ждать в очереди."                                                             env:"JOBS_QUEUE_SIZE"       yaml:"queue_size"`
	RunTimeout      time.Duration `comment:"Лимит времени исполнения запуска, включая доставку."                                                 env:"JOBS_RUN_TIMEOUT"      yaml:"run_timeout"`
	QueueTimeout    time.Duration `comment:"Лимит времени ожидания запуска в очереди."                                                           env:"JOBS_QUEUE_TIMEOUT"    yaml:"queue_timeout"`
	ShutdownTimeout time.Duration `comment:"Сколько ждать активные запуски при остановке сервиса."                                               env:"JOBS_SHUTDOWN_TIMEOUT" yaml:"shutdown_timeout"`
}

func defaultJobs() jobs {
	return jobs{
		Concurrency:     defaultJobsConcurrency,
		QueueSize:       defaultJobsQueueSize,
		RunTimeout:      defaultJobsRunTimeout,
		QueueTimeout:    defaultJobsQueueTimeout,
		ShutdownTimeout: defaultJobsShutdown,
	}
}

type runConfig struct {
	Workdir           string `comment:"Родительский каталог для рабочих каталогов запусков. Пустое значение использует системный временный каталог."                                                                                                env:"RUN_WORKDIR"             yaml:"workdir"`
	MaxResultBytes    int64  `comment:"Суммарный лимит результатов одного запуска в байтах."                                                                                                                                                        env:"RUN_MAX_RESULT_BYTES"    yaml:"max_result_bytes"`
	WorkspaceMaxBytes int64  `comment:"Лимит рабочего каталога одного запуска в байтах."                                                                                                                                                            env:"RUN_WORKSPACE_MAX_BYTES" yaml:"workspace_max_bytes"`
}

type storageConfig struct {
	Path     string `comment:"Постоянный локальный каталог вне web-root. Обязателен при включённом ЛК."                                                       env:"STORAGE_PATH"      yaml:"path"`
	MaxBytes int64  `comment:"Общая квота хранилища результатов в байтах."                                                                                    env:"STORAGE_MAX_BYTES" yaml:"max_bytes"`
}

type retentionConfig struct {
	Artifacts time.Duration `comment:"Срок хранения файлов после завершения запуска." env:"ARTIFACTS_RETENTION" yaml:"artifacts"`
	// Audit задаёт срок хранения записей журнала аудита.
	Audit time.Duration `comment:"Срок хранения аудита. Минимум 365 суток (8760h)." env:"AUDIT_RETENTION" yaml:"audit"`
}

type exportConfig struct {
	ChromiumPath string `comment:"Путь к Chromium. Пустое значение — поиск в PATH." env:"EXPORT_CHROMIUM_PATH" yaml:"chromium_path"`
}

// secrets содержит ключ шифрования секретов.
type secrets struct {
	// Key содержит ключ шифрования сохранённых секретов.
	Key secret.String `comment:"Ключ AES-256: base64 от 32 байт (например, openssl rand -base64 32)." env:"SECRETS_KEY" yaml:"key"`
}

// delivery содержит настройки доставки отчётов.
type delivery struct {
	// Retry содержит интервалы повторной доставки.
	Retry deliveryRetry `yaml:"retry"`
}

// deliveryRetry задаёт интервалы повторных попыток доставки.
type deliveryRetry struct {
	// Delays задаёт задержки между повторными попытками.
	Delays retry.Delays `comment:"Паузы между повторами неудавшейся отправки; попыток = пауз + 1. Пустой список — без повторов." env-default:"1s,5s,15s" yaml:"delays"`
}

// timeout содержит таймаут завершения сервиса.
type timeout struct {
	// Shutdown ограничивает время завершения сервиса.
	Shutdown time.Duration `comment:"Shutdown — максимальное время на корректное завершение приложения.\nЗа это время должны завершиться все активные операции.\nЕсли указать слишком маленький период не все процеесы могут завершится корректно" env:"SHUTDOWN_TIMEOUT" env-default:"10s" yaml:"shutdown"`
}

// Load загружает конфигурацию из файла или из переменных окружения.
func Load(path string) (*Config, error) {
	cfg := Config{
		Runs:           runlog.Config{Retention: runlog.DefaultRetention},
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
	}

	configPath := fetchConfigPath(path)
	envConfig := strings.EqualFold(filepath.Ext(configPath), ".env")

	// При явном файле окружения cleanenv сам разбирает его один раз.
	if !envConfig {
		err := godotenv.Load()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, envFileError(".env", err)
		}
	}

	if configPath == "" {
		if err := cleanenv.ReadEnv(&cfg); err != nil {
			return nil, fmt.Errorf("read environment: %w", err)
		}
	} else if err := cleanenv.ReadConfig(configPath, &cfg); err != nil {
		if envConfig {
			return nil, envFileError(configPath, err)
		}

		return nil, fmt.Errorf("read configuration file: %w", err)
	}

	registerSecrets(&cfg)

	return &cfg, nil
}

// Парсер .env включает значение или остаток файла в текст ошибки.
func envFileError(path string, err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr
	}

	return fmt.Errorf("cannot parse environment file %q", path)
}

// registerSecrets передаёт все секреты конфига в secret.Redact.
func registerSecrets(cfg *Config) {
	// DSN основной БД регистрируется при его построении в postgres.Config.getDSN.
	secret.Register(
		cfg.Database.Password,
		cfg.TgBot.TelegramToken,
		cfg.MaxBot.Token,
		cfg.SMTP.Password,
		cfg.SMB.Password,
		cfg.Secrets.Key,
		ldapBindPassword(cfg),
	)
}

// ldapBindPassword передаёт пароль сервисной учётки в общий реестр маскирования секретов.
func ldapBindPassword(cfg *Config) secret.String {
	if cfg.Web.LDAP == nil {
		return ""
	}

	return cfg.Web.LDAP.BindPassword
}

// ReportLocation загружает часовой пояс отчётов и расписаний.
func (c Config) ReportLocation() (*time.Location, error) {
	loc, err := time.LoadLocation(c.ReportTimezone)
	if err != nil || c.ReportTimezone == "" || c.ReportTimezone == "Local" {
		return nil, errors.New("report_timezone: must be an IANA time zone")
	}

	return loc, nil
}

// Validate проверяет настройки приложения.
func (c Config) Validate() error {
	var errs []error

	need := func(path string, empty bool) {
		if empty {
			errs = append(errs, fmt.Errorf("%s: not set", path))
		}
	}

	need("telegram.telegram_token", c.TgBot.TelegramToken == "")
	need("database.host", c.Database.Host == "")
	need("database.user", c.Database.User == "")
	need("database.name", c.Database.Name == "")
	need(
		"storage.path",
		c.Web.Enabled && strings.TrimSpace(c.Storage.Path) == "",
	)

	for _, field := range []struct {
		name string
		ok   bool
	}{
		{"jobs.concurrency", c.Jobs.Concurrency > 0},
		{"jobs.queue_size", c.Jobs.QueueSize > 0},
		{"jobs.run_timeout", c.Jobs.RunTimeout > 0},
		{"jobs.queue_timeout", c.Jobs.QueueTimeout > 0},
		{"jobs.shutdown_timeout", c.Jobs.ShutdownTimeout > 0},
		{"storage.max_bytes", c.Storage.MaxBytes > 0},
		{"run.max_result_bytes", c.Run.MaxResultBytes > 0},
		{"run.workspace_max_bytes", c.Run.WorkspaceMaxBytes > 0},
		{"retention.artifacts", c.Retention.Artifacts > 0},
		{"runs.retention", c.Runs.Retention > 0},
	} {
		if !field.ok {
			errs = append(
				errs,
				fmt.Errorf("%s: must be positive", field.name),
			)
		}
	}

	if c.Retention.Audit < audit.MinRetention {
		errs = append(
			errs,
			errors.New("retention.audit: must be at least 365 days (8760h)"),
		)
	}

	if _, err := c.ReportLocation(); err != nil {
		errs = append(errs, err)
	}

	if err := c.DuckDB.Validate(); err != nil {
		errs = append(errs, err)
	}

	if c.SMTP.Host != "" {
		need("smtp.email", c.SMTP.Email == "")
		need("smtp.password", c.SMTP.Password == "")
		need("smtp.port", c.SMTP.Port == "")
	}

	if c.SMB.Active {
		need("smb.address", c.SMB.Address == "")
		need("smb.user", c.SMB.User == "")
		need("smb.password", c.SMB.Password == "")
		need("smb.share", c.SMB.Share == "")
	}

	if c.MaxBot.Enabled {
		need("max.max_token", c.MaxBot.Token == "")
	}

	if c.Secrets.Key != "" {
		_, err := secret.NewCipher(c.Secrets.Key.Value())

		errs = append(errs, err)
	}

	return errors.Join(
		append(errs, c.Log.Validate(), c.HTTP.Validate(), c.Web.Validate())...)
}

// Только отсутствие стандартного файла допускает загрузку из окружения.
// Подмена явно указанного файла могла бы направить восстановление в другую БД.
func fetchConfigPath(path string) string {
	if path != "" {
		return path
	}

	if configured := os.Getenv("CONFIG_PATH"); configured != "" {
		return configured
	}

	const fallback = "./config.yaml"

	if _, err := os.Stat(fallback); errors.Is(err, fs.ErrNotExist) {
		return ""
	}

	return fallback
}
