package postgres

import (
	"net"
	"net/url"
	"strconv"
	"time"

	"prism/internal/pkg/secret"
)

// Режимы ниже задают допустимые значения параметра sslmode в PostgreSQL DSN.
const (
	// sslDisable отключает TLS для подключения PostgreSQL.
	sslDisable = "disable"
	// sslRequire требует TLS без проверки сертификата.
	sslRequire = "require"
	// sslVerifyCa проверяет центр сертификации TLS.
	sslVerifyCa = "verify-ca"
	// sslVerifyFull проверяет центр сертификации и имя сервера.
	sslVerifyFull = "verify-full"
	// sslAllow разрешает TLS при доступности.
	sslAllow = "allow"
	// sslPrefer предпочитает TLS при доступности.
	sslPrefer = "prefer"
)

// Config содержит параметры подключения и настройки пула PostgreSQL.
type Config struct {
	// Port задаёт порт PostgreSQL.
	Port int `comment:"Порт для подключения к базе" env:"PRISM_DATABASE_PORT" env-default:"5432" yaml:"port"`
	// Host задаёт адрес сервера PostgreSQL.
	Host string `comment:"Адрес базы данных" env:"PRISM_DATABASE_HOST" env-default:"localhost" yaml:"host"`
	// User задаёт пользователя PostgreSQL.
	User string `Comment:"Пользователь" env:"PRISM_DATABASE_USER" env-default:"user" yaml:"user"`
	// Password содержит пароль пользователя PostgreSQL.
	Password secret.String `comment:"Пароль для подключения" env:"PRISM_DATABASE_PASSWORD" env-default:"password" yaml:"password"`
	// Name задаёт имя базы PostgreSQL.
	Name string `comment:"Имя базы данных" env:"PRISM_DATABASE_NAME" env-default:"prism" yaml:"name"`
	// SSL задаёт режим проверки TLS-соединения.
	SSL string `comment:"SSL режим: (disable|require|verify-ca|verify-full|allow|prefer)" env:"PRISM_DATABASE_SSL_MODE" env-default:"false" yaml:"sslmode"`

	// MaxConns ограничивает число соединений в пуле.
	MaxConns int `comment:"Максимально количество соединений" env:"PRISM_DATABASE_MAX_CONNS" env-default:"10" yaml:"max_conns"`
	// MaxIdleConns сохраняет совместимый параметр; pgxpool не ограничивает число простаивающих соединений отдельно.
	MaxIdleConns int `comment:"Максимальное количество ожидающий соединений" env:"PRISM_DATABASE_MAX_IDLE_CONNS" env-default:"2" yaml:"max_idle_conns"`
	// MaxConnLifeTime ограничивает время жизни соединения.
	MaxConnLifeTime time.Duration `comment:"Максимальное время жизни одного соединения" env:"PRISM_DATABASE_MAX_CONN_LIFE_TIME" env-default:"30m" yaml:"max_conn_life_time"`
	// MaxConnIdleTime ограничивает время простоя соединения.
	MaxConnIdleTime time.Duration `comment:"Максимальное время ожидания соединения" env:"PRISM_DATABASE_MAX_CONN_IDLE_TIME" env-default:"5m" yaml:"max_conn_idle_time"`

	// DatabaseConnect ограничивает время подключения к PostgreSQL.
	DatabaseConnect time.Duration `comment:"Таймаут на подключения к базе данных" env:"PRISM_DATABASE_CONNECT_TIMEOUT" env-default:"30s" yaml:"database_connect"`

	// DSN содержит построенную строку подключения, скрытую при выводе конфигурации.
	DSN secret.String `yaml:"-"`
}

// getDSN создаёт строку подключения PostgreSQL с допустимым режимом TLS и регистрирует её как секрет.
func (pc *Config) getDSN() secret.String {
	mode := sslDisable
	modes := map[string]struct{}{
		sslDisable:    {},
		sslRequire:    {},
		sslVerifyCa:   {},
		sslVerifyFull: {},
		sslAllow:      {},
		sslPrefer:     {},
	}

	// Режим TLS вне списка заменяется на disable, чтобы DSN оставался допустимым.
	if _, ok := modes[pc.SSL]; ok {
		mode = pc.SSL
	}

	dsn := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(pc.User, pc.Password.Value()),
		Host:   net.JoinHostPort(pc.Host, strconv.Itoa(pc.Port)),
		Path:   pc.Name,
	}

	q := dsn.Query()
	q.Set("sslmode", mode)
	q.Set("connect_timeout", strconv.Itoa(int(pc.DatabaseConnect.Seconds())))

	dsn.RawQuery = q.Encode()

	pc.DSN = secret.String(dsn.String())
	// в DSN пароль URL-кодирован и может не совпасть с зарегистрированным Password
	secret.Register(pc.DSN)

	return pc.DSN
}
