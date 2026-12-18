// Package http собирает HTTP-сервер личного кабинета и его маршруты.
package http

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Config задаёт адрес и ограничения HTTP-сервера.
type Config struct {
	// Host сетевой адрес прослушивания.
	Host string `comment:"HTTP server host" env:"PRISM_HTTP_HOST" env-default:"0.0.0.0" yaml:"host"`
	// Port порт HTTP-сервера.
	Port int `comment:"HTTP server port" env:"PRISM_HTTP_PORT" env-default:"8080" yaml:"port"`
	// ReadTimeout хранит значение read timeout.
	ReadTimeout time.Duration `comment:"HTTP server read timeout" env:"PRISM_HTTP_READ_TIMEOUT" env-default:"5s" yaml:"read_timeout"`
	// ReadHeaderTimeout хранит значение read header timeout.
	ReadHeaderTimeout time.Duration `comment:"HTTP server read header timeout" env:"PRISM_HTTP_READ_HEADER_TIMEOUT" env-default:"5s" yaml:"read_header_timeout"`
	// WriteTimeout хранит значение write timeout.
	WriteTimeout time.Duration `comment:"HTTP server write timeout" env:"PRISM_HTTP_WRITE_TIMEOUT" env-default:"6m" yaml:"write_timeout"`
	// IdleTimeout хранит значение idle timeout.
	IdleTimeout time.Duration `comment:"HTTP server idle timeout" env:"PRISM_HTTP_IDLE_TIMEOUT" env-default:"120s" yaml:"idle_timeout"`

	// MaxHeaderBytes хранит значение max header bytes.
	MaxHeaderBytes int `comment:"HTTP server max header bytes" env:"PRISM_HTTP_MAX_HEADER_BYTES" env-default:"1048576" yaml:"max_header_bytes"`
	// MaxHeaderValueCount хранит значение max header value count.
	MaxHeaderValueCount int `comment:"HTTP server max header value count" env:"PRISM_HTTP_MAX_HEADER_VALUES" env-default:"40" yaml:"max_header_value_count"`
	// MaxBodyBytes хранит значение max body bytes.
	MaxBodyBytes int64 `comment:"HTTP server max body bytes" env:"PRISM_HTTP_MAX_BODY_BYTES" env-default:"10485760" yaml:"max_body_bytes"`
}

// Addr возвращает адрес прослушивания HTTP-сервера.
func (cfg *Config) Addr() string {
	return net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
}

// Validate проверяет конфигурацию HTTP-сервера.
func (cfg *Config) Validate() error {
	var errs []error

	if strings.TrimSpace(cfg.Host) == "" {
		errs = append(errs, errors.New("host is required"))
	}

	if cfg.Port < 1 || cfg.Port > 65535 {
		errs = append(errs, fmt.Errorf(
			"port must be between 1 and 65535, got %d",
			cfg.Port,
		))
	}

	if cfg.ReadTimeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"read timeout must be positive, got %s",
			cfg.ReadTimeout,
		))
	}

	if cfg.WriteTimeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"write timeout must be positive, got %s",
			cfg.WriteTimeout,
		))
	}

	if cfg.IdleTimeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"idle timeout must be positive, got %s",
			cfg.IdleTimeout,
		))
	}

	if cfg.MaxBodyBytes <= 0 {
		errs = append(errs, fmt.Errorf(
			"max body bytes must be positive, got %d",
			cfg.MaxBodyBytes,
		))
	}

	return errors.Join(errs...)
}
